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
	// Dial opens a dedicated connection, for upgrades and peers that can't pool.
	Dial(ctx context.Context, edgeID string, route Route, scheme, clientAddr string) (net.Conn, error)
	// RoundTrip relays one request over a shared connection (see forward_pool.go).
	RoundTrip(ctx context.Context, edgeID string, fr *forwardRequest) (*http.Response, error)
	// Close drops idle shared connections.
	Close()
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
	pool      *http.Transport

	mu          sync.RWMutex
	edgeCache   map[string]cachedEdgeAddr
	legacyPeers map[string]time.Time // peer address -> when to try pooling again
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
	f := &dialForwarder{
		reg:         reg,
		token:       cfg.InternalToken,
		timeout:     forwardDialTimeout,
		clientTLS:   clientTLS,
		edgeCache:   make(map[string]cachedEdgeAddr),
		legacyPeers: make(map[string]time.Time),
	}
	f.pool = f.newPool()
	return f
}

func (noForwarder) Dial(context.Context, string, Route, string, string) (net.Conn, error) {
	return nil, errNoForward
}

func (noForwarder) RoundTrip(context.Context, string, *forwardRequest) (*http.Response, error) {
	return nil, errNoForward
}

func (noForwarder) Close() {}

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
	conn, err := f.connect(ctx, addr, f.clientTLS.Clone())
	if err == nil {
		err = f.writeHeader(conn, scheme, clientAddr)
	}
	if err != nil {
		f.invalidateEdge(edgeID)
		return nil, fmt.Errorf("server: forward %s: %w", route.Key(), err)
	}
	return conn, nil
}

// connect opens a mutually authenticated TLS connection to a peer edge.
func (f *dialForwarder) connect(ctx context.Context, addr string, conf *tls.Config) (*tls.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	conn := tls.Client(raw, conf)
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("tls handshake %s: %w", addr, err)
	}
	return conn, nil
}

// writeHeader sends the forward header with this connection's token proof,
// closing the connection on failure.
func (f *dialForwarder) writeHeader(conn *tls.Conn, scheme, clientAddr string) error {
	proof, err := forwardChannelProof(conn.ConnectionState(), f.token)
	if err == nil {
		_ = conn.SetWriteDeadline(time.Now().Add(f.timeout))
		err = proto.WriteStreamInit(conn, &proto.StreamInit{
			Proto:      scheme,
			RemoteAddr: clientAddr,
			Meta:       map[string]string{forwardTokenMeta: proof},
		})
		_ = conn.SetWriteDeadline(time.Time{})
	}
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("write header: %w", err)
	}
	return nil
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

// forwardHTTP relays an HTTP/1.1 request to the edge that owns host when it is
// homed elsewhere. handled is false when no other edge owns host; keepAlive
// reports whether conn can serve another request.
func (s *Server) forwardHTTP(conn net.Conn, br *bufio.Reader, req *http.Request, host, scheme string) (handled, keepAlive bool) {
	lctx, lcancel := context.WithTimeout(context.Background(), forwardDialTimeout)
	b, ok, err := s.reg.Lookup(lctx, Route{Host: host})
	lcancel()
	if err != nil || !ok || b.EdgeID == s.cfg.EdgeID {
		return false, false
	}

	if !isUpgrade(req) && req.Method != http.MethodConnect {
		if keepAlive, err := s.forwardHTTPPooled(conn, req, b.EdgeID, host, scheme); err == nil {
			return true, keepAlive
		}
	}

	// Upgrades and older peers: weld this connection to a dedicated one.
	ctx, cancel := context.WithTimeout(context.Background(), forwardDialTimeout)
	defer cancel()
	peer, err := s.dialForwardWithRetry(ctx, b.EdgeID, host, scheme, conn.RemoteAddr().String())
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_dial").Inc()
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
		return true, false
	}
	if err := req.Write(peer); err != nil {
		_ = peer.Close()
		s.metrics.Errors.WithLabelValues("forward_write").Inc()
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
		return true, false
	}
	s.metrics.Forwards.WithLabelValues("out").Inc()
	up, down := rawJoin(conn, br, peer, nil)
	s.metrics.countBytes(up, down)
	return true, false
}

// forwardHTTPSRequest relays a single HTTP/2 or HTTP/3 request to the owning
// peer edge, returning true if it handled the response (success or 502) and
// false if host is unknown on all peers.
func (s *Server) forwardHTTPSRequest(w http.ResponseWriter, r *http.Request, host, scheme string) bool {
	lctx, lcancel := context.WithTimeout(r.Context(), forwardDialTimeout)
	b, ok, err := s.reg.Lookup(lctx, Route{Host: host})
	lcancel()
	if err != nil || !ok || b.EdgeID == s.cfg.EdgeID {
		return false
	}

	upload := r.Body
	fr := newForwardRequest(r, scheme, r.RemoteAddr, func() { _ = upload.Close() })
	resp, err := s.forwardRoundTrip(r.Context(), b.EdgeID, host, fr)
	if errors.Is(err, errForwardLegacyPeer) {
		s.forwardHTTPSDedicated(w, r, b.EdgeID, host, scheme)
		return true
	}
	if err != nil {
		s.countForwardError(r.Context(), err)
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return true
	}
	defer func() { _ = resp.Body.Close() }()
	down, err := s.writeForwardedResponse(w, resp)
	s.metrics.countBytes(fr.uploaded(), down)
	abortIfBroken(err)
	return true
}

// forwardHTTPSDedicated relays one request to an older peer over a connection
// of its own.
func (s *Server) forwardHTTPSDedicated(w http.ResponseWriter, r *http.Request, edgeID, host, scheme string) {
	ctx, cancel := context.WithTimeout(r.Context(), forwardDialTimeout)
	defer cancel()
	peer, err := s.dialForwardWithRetry(ctx, edgeID, host, scheme, r.RemoteAddr)
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_dial").Inc()
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return
	}
	defer func() { _ = peer.Close() }()

	if err := r.Write(peer); err != nil {
		s.metrics.Errors.WithLabelValues("forward_write").Inc()
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return
	}
	sbr := getBufioReader(peer)
	defer putBufioReader(sbr)
	resp, err := http.ReadResponse(sbr, r)
	if err != nil {
		s.metrics.Errors.WithLabelValues("forward_bad_response").Inc()
		http.Error(w, "502 bad upstream response", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	down, err := s.writeForwardedResponse(w, resp)
	s.metrics.countBytes(0, down)
	abortIfBroken(err)
}

// writeForwardedResponse relays a peer edge's response and returns its body size,
// with an error if the body did not arrive or leave in full.
func (s *Server) writeForwardedResponse(w http.ResponseWriter, resp *http.Response) (int64, error) {
	s.metrics.Forwards.WithLabelValues("out").Inc()
	removeHopByHopHeaders(resp.Header)
	copyHeader(w.Header(), resp.Header)
	s.setAltSvc(w.Header())
	w.WriteHeader(resp.StatusCode)
	return copyWithFlush(w, resp.Body, shouldFlushResponse(resp))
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
