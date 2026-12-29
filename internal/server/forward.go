package server

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

// errNoForward is returned by the no-op forwarder used in single-edge mode
// (TRQSH_FORWARD_ADDR unset): there is no peer to hand a connection to.
var errNoForward = errors.New("server: cross-edge forwarding disabled")

// Forward header framing + timeouts. Inter-edge hops wrap TCP in TLS 1.3 and
// bind authentication to the exact TLS session via ExportKeyingMaterial +
// HMAC-SHA256(InternalToken, ekm), so customer traffic is encrypted in transit
// across regions AND an active MITM cannot replay or forge the shared token.
const (
	forwardTokenMeta        = "fwd_token"
	forwardBindingLabel     = "EXPORTER-trqsh-forward-v1"
	forwardDialTimeout      = 10 * time.Second
	forwardHandshakeTimeout = 10 * time.Second
	forwardEdgeCacheTTL     = 15 * time.Second
)

// forwardChannelProof computes a channel-bound HMAC proving knowledge of token
// for this exact TLS 1.3 connection without ever sending the raw token.
func forwardChannelProof(state tls.ConnectionState, token string) (string, error) {
	ekm, err := state.ExportKeyingMaterial(forwardBindingLabel, nil, 32)
	if err != nil {
		return "", fmt.Errorf("server: forward ekm: %w", err)
	}
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write(ekm)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

const forwardMeshServerName = "trqsh-edge-mesh"

// forwardMeshCert deterministically derives an Ed25519 self-signed mTLS 1.3
// certificate and matching trust pool from the shared InternalToken. Because
// Ed25519 keygen and signing are deterministic (RFC 8032), every edge sharing
// the same InternalToken derives the exact same cert and performs full mutual
// TLS 1.3 certificate verification without InsecureSkipVerify or external PKI.
func forwardMeshCert(token string) (tls.Certificate, *x509.CertPool, error) {
	seed := sha256.Sum256([]byte("trqsh-edge-mesh-v1:" + token))
	priv := ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)

	serialSum := sha256.Sum256([]byte("trqsh-edge-mesh-serial:" + token))
	serial := new(big.Int).SetBytes(serialSum[:16])
	if serial.Sign() == 0 {
		serial.SetInt64(1)
	}

	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: forwardMeshServerName},
		DNSNames:              []string{forwardMeshServerName},
		NotBefore:             time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(nil, &tmpl, &tmpl, pub, priv)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("server: forward cert: %w", err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("server: parse forward cert: %w", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: parsed}
	return cert, pool, nil
}

func generateForwardServerTLSConfig(token string) (*tls.Config, error) {
	cert, pool, err := forwardMeshCert(token)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}, nil
}

func generateForwardClientTLSConfig(token string) (*tls.Config, error) {
	cert, pool, err := forwardMeshCert(token)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      pool,
		ServerName:   forwardMeshServerName,
		MinVersion:   tls.VersionTLS13,
	}, nil
}

// Forwarder hands a public connection off to the edge that actually owns a route.
type Forwarder interface {
	Dial(ctx context.Context, edgeID string, route Route, scheme, clientAddr string) (net.Conn, error)
}

type cachedEdgeAddr struct {
	addr      string
	expiresAt time.Time
}

// dialForwarder resolves EdgeID -> address via the shared registry (with short
// in-memory caching), dials TLS 1.3 to the peer's forwarding listener, and
// proves channel-bound token possession.
type dialForwarder struct {
	reg       Registry
	token     string
	timeout   time.Duration
	clientTLS *tls.Config

	mu        sync.RWMutex
	edgeCache map[string]cachedEdgeAddr
}

type noForwarder struct{}

func newForwarder(cfg Config, reg Registry) Forwarder {
	if cfg.ForwardAddr == "" || cfg.InternalToken == "" {
		return noForwarder{}
	}
	clientTLS, err := generateForwardClientTLSConfig(cfg.InternalToken)
	if err != nil {
		return noForwarder{}
	}
	return &dialForwarder{
		reg:       reg,
		token:     cfg.InternalToken,
		timeout:   forwardDialTimeout,
		clientTLS: clientTLS,
		edgeCache: make(map[string]cachedEdgeAddr),
	}
}

func (noForwarder) Dial(context.Context, string, Route, string, string) (net.Conn, error) {
	return nil, errNoForward
}

func (f *dialForwarder) lookupEdgeAddr(ctx context.Context, edgeID string) (string, bool, error) {
	now := time.Now()
	f.mu.RLock()
	if e, ok := f.edgeCache[edgeID]; ok && now.Before(e.expiresAt) {
		f.mu.RUnlock()
		return e.addr, true, nil
	}
	f.mu.RUnlock()

	addr, ok, err := f.reg.LookupEdge(ctx, edgeID)
	if err != nil || !ok {
		return addr, ok, err
	}
	f.mu.Lock()
	f.edgeCache[edgeID] = cachedEdgeAddr{addr: addr, expiresAt: now.Add(forwardEdgeCacheTTL)}
	f.mu.Unlock()
	return addr, true, nil
}

func (f *dialForwarder) invalidateEdge(edgeID string) {
	f.mu.Lock()
	delete(f.edgeCache, edgeID)
	f.mu.Unlock()
}

func (f *dialForwarder) Dial(ctx context.Context, edgeID string, route Route, scheme, clientAddr string) (net.Conn, error) {
	addr, ok, err := f.lookupEdgeAddr(ctx, edgeID)
	if err != nil {
		return nil, fmt.Errorf("server: forward %s: resolve edge %q: %w", route.Key(), edgeID, err)
	}
	if !ok {
		return nil, fmt.Errorf("server: forward %s: edge %q has no forwarding address", route.Key(), edgeID)
	}
	d := net.Dialer{Timeout: f.timeout}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		f.invalidateEdge(edgeID)
		return nil, fmt.Errorf("server: forward %s: dial %s: %w", route.Key(), addr, err)
	}
	tlsConn := tls.Client(raw, f.clientTLS.Clone())
	hctx, cancel := context.WithTimeout(ctx, f.timeout)
	err = tlsConn.HandshakeContext(hctx)
	cancel()
	if err != nil {
		_ = raw.Close()
		f.invalidateEdge(edgeID)
		return nil, fmt.Errorf("server: forward %s: tls handshake %s: %w", route.Key(), addr, err)
	}
	proof, err := forwardChannelProof(tlsConn.ConnectionState(), f.token)
	if err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	hdr := &proto.StreamInit{
		Proto:      scheme,
		RemoteAddr: clientAddr,
		Meta:       map[string]string{forwardTokenMeta: proof},
	}
	_ = tlsConn.SetWriteDeadline(time.Now().Add(f.timeout))
	if err := proto.WriteStreamInit(tlsConn, hdr); err != nil {
		_ = tlsConn.Close()
		f.invalidateEdge(edgeID)
		return nil, fmt.Errorf("server: forward %s: write header to %s: %w", route.Key(), addr, err)
	}
	_ = tlsConn.SetWriteDeadline(time.Time{})
	return tlsConn, nil
}

// forwardingEnabled reports whether this edge joins the forwarding mesh. An
// unauthenticated internal listener would be dangerous, so a token is required.
func (s *Server) forwardingEnabled() bool {
	return s.cfg.ForwardAddr != "" && s.cfg.InternalToken != ""
}

// edgeTTL is the lease for this edge's forwarding-address key, mirroring the route
// binding TTL (2× the heartbeat). Zero HeartbeatInterval (tests) => no expiry.
func (s *Server) edgeTTL() time.Duration {
	if s.cfg.HeartbeatInterval <= 0 {
		return 0
	}
	return 2 * s.cfg.HeartbeatInterval
}

// forwardHTTP hands an HTTP/1.1 connection to the edge that owns host when it
// is homed elsewhere.
func (s *Server) forwardHTTP(conn net.Conn, br *bufio.Reader, req *http.Request, host, scheme string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), forwardDialTimeout)
	defer cancel()

	b, ok, err := s.reg.Lookup(ctx, Route{Host: host})
	if err != nil || !ok || b.EdgeID == s.cfg.EdgeID {
		return false
	}

	peer, err := s.dialForwardWithRetry(ctx, b.EdgeID, host, scheme, conn.RemoteAddr().String())
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_dial").Inc()
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
		return true
	}
	if err := req.Write(peer); err != nil {
		_ = peer.Close()
		s.metrics.Errors.WithLabelValues("forward_write").Inc()
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
		return true
	}
	s.metrics.Forwards.WithLabelValues("out").Inc()
	up, down := rawJoin(conn, br, peer)
	s.metrics.countBytes(up, down)
	return true
}

// forwardHTTPSRequest relays a single HTTP/2 or HTTP/3 request to the owning
// peer edge over the encrypted inter-edge hop, returning true if it handled
// the response (success or 502) and false if host is unknown on all peers.
func (s *Server) forwardHTTPSRequest(w http.ResponseWriter, r *http.Request, host, scheme string) bool {
	ctx, cancel := context.WithTimeout(r.Context(), forwardDialTimeout)
	defer cancel()

	b, ok, err := s.reg.Lookup(ctx, Route{Host: host})
	if err != nil || !ok || b.EdgeID == s.cfg.EdgeID {
		return false
	}
	peer, err := s.dialForwardWithRetry(ctx, b.EdgeID, host, scheme, r.RemoteAddr)
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_dial").Inc()
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return true
	}
	defer func() { _ = peer.Close() }()

	if err := r.Write(peer); err != nil {
		s.metrics.Errors.WithLabelValues("forward_write").Inc()
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return true
	}
	sbr := getBufioReader(peer)
	defer putBufioReader(sbr)
	resp, err := http.ReadResponse(sbr, r)
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_bad_response").Inc()
		http.Error(w, "502 bad upstream response", http.StatusBadGateway)
		return true
	}
	defer func() { _ = resp.Body.Close() }()

	s.metrics.Forwards.WithLabelValues("out").Inc()
	removeHopByHopHeaders(resp.Header)
	copyHeader(w.Header(), resp.Header)
	s.setAltSvc(w.Header())
	w.WriteHeader(resp.StatusCode)
	down, _ := copyWithFlush(w, resp.Body, shouldFlushResponse(resp))
	s.metrics.countBytes(0, down)
	return true
}

// dialForwardWithRetry resolves the owning edge and dials it, retrying ONCE after a
// fresh registry lookup if the first peer is gone.
func (s *Server) dialForwardWithRetry(ctx context.Context, edgeID, host, scheme, clientAddr string) (net.Conn, error) {
	peer, err := s.fwd.Dial(ctx, edgeID, Route{Host: host}, scheme, clientAddr)
	if err == nil {
		return peer, nil
	}
	b, ok, lerr := s.reg.Lookup(ctx, Route{Host: host})
	if lerr != nil || !ok || b.EdgeID == s.cfg.EdgeID || b.EdgeID == edgeID {
		return nil, err
	}
	return s.fwd.Dial(ctx, b.EdgeID, Route{Host: host}, scheme, clientAddr)
}

type forwardedConn struct {
	net.Conn
	remote net.Addr
}

func (c *forwardedConn) RemoteAddr() net.Addr { return c.remote }

type forwardAddr string

func (a forwardAddr) Network() string { return "tcp" }
func (a forwardAddr) String() string  { return string(a) }
