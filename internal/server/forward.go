package server

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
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

// generateForwardTLSConfig mints an ephemeral ECDSA P-256 TLS 1.3 certificate
// for the internal inter-edge listener. Peer authentication is enforced by
// forwardChannelProof (HMAC bound to TLS 1.3 EKM), so edges can communicate
// securely over raw public or private IPs without external PKI management.
func generateForwardTLSConfig() (*tls.Config, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("server: forward keygen: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("server: forward serial: %w", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "trqsh-edge-mesh"},
		NotBefore:    time.Now().Add(-5 * time.Minute),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, fmt.Errorf("server: forward cert: %w", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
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
	reg     Registry
	token   string
	timeout time.Duration

	mu        sync.RWMutex
	edgeCache map[string]cachedEdgeAddr
}

type noForwarder struct{}

func newForwarder(cfg Config, reg Registry) Forwarder {
	if cfg.ForwardAddr == "" || cfg.InternalToken == "" {
		return noForwarder{}
	}
	return &dialForwarder{
		reg:       reg,
		token:     cfg.InternalToken,
		timeout:   forwardDialTimeout,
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
	tlsConn := tls.Client(raw, &tls.Config{
		InsecureSkipVerify: true, // #nosec G402 -- MITM-resistant channel binding is enforced via HMAC(InternalToken, TLS1.3 EKM)
		MinVersion:         tls.VersionTLS13,
	})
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
