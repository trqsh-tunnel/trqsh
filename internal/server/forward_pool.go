package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Pooled inter-edge forwarding.
//
// Opening an inter-edge connection costs three round trips (TCP, TLS, first
// request), i.e. ~450 ms between distant regions. Ordinary HTTP requests
// therefore share long-lived HTTP/2 connections between edges. Each connection
// is authenticated once with the same mTLS + channel-bound proof as a dedicated
// one; every request then carries its own visitor address and scheme.
//
// Support is negotiated with ALPN. A peer running an older release does not
// answer "h2", and requests to it keep using dedicated connections, as do
// upgrades (WebSockets), which need a raw byte stream.
const (
	forwardPoolALPN = "h2"
	// forwardProtoPool in the forward header marks a pooled connection.
	forwardProtoPool = "h2"

	// Per-request metadata. The sending edge always overwrites these and the
	// receiving edge removes them, so a visitor can neither set nor see them.
	forwardAddrHeader   = "X-Trqsh-Forward-Addr"
	forwardSchemeHeader = "X-Trqsh-Forward-Scheme"

	// Health checks: a silently dead peer is dropped within about 15 s.
	forwardPingInterval = 10 * time.Second
	forwardPingTimeout  = 5 * time.Second
	// Requests beyond this many at once open another connection.
	forwardPoolStreams = 100
	// How long to use dedicated connections before asking an older peer again.
	forwardLegacyTTL = time.Minute
)

// errForwardLegacyPeer means the peer cannot pool. The request was not touched
// and must be sent over a dedicated connection.
var errForwardLegacyPeer = errors.New("server: peer edge does not support pooled forwarding")

// forwardDialError means no connection was made, so the request was not sent
// and may be retried elsewhere.
type forwardDialError struct{ err error }

func (e *forwardDialError) Error() string { return e.err.Error() }
func (e *forwardDialError) Unwrap() error { return e.err }

func (f *dialForwarder) newPool() *http.Transport {
	return &http.Transport{
		DialTLSContext:     f.dialPooled,
		ForceAttemptHTTP2:  true,
		DisableCompression: true, // relay the app's encoding untouched
		HTTP2: &http.HTTP2Config{
			SendPingTimeout: forwardPingInterval,
			PingTimeout:     forwardPingTimeout,
		},
	}
}

// dialPooled opens one authenticated HTTP/2 connection to a peer edge.
func (f *dialForwarder) dialPooled(ctx context.Context, _, addr string) (net.Conn, error) {
	conf := f.clientTLS.Clone()
	conf.NextProtos = []string{forwardPoolALPN}
	conn, err := f.connect(ctx, addr, conf)
	if err != nil {
		return nil, &forwardDialError{err}
	}
	if conn.ConnectionState().NegotiatedProtocol != forwardPoolALPN {
		_ = conn.Close()
		f.mu.Lock()
		f.legacyPeers[addr] = time.Now().Add(forwardLegacyTTL)
		f.mu.Unlock()
		return nil, errForwardLegacyPeer
	}
	if err := f.writeHeader(conn, forwardProtoPool, ""); err != nil {
		return nil, &forwardDialError{err}
	}
	return conn, nil
}

func (f *dialForwarder) isLegacyPeer(addr string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return time.Now().Before(f.legacyPeers[addr])
}

// forwardRequest is one visitor request to relay to a peer edge.
type forwardRequest struct {
	req        *http.Request
	scheme     string
	clientAddr string
	body       *forwardBody // nil when the request has none
}

// newForwardRequest wraps req for relaying. unblock must make a pending read of
// its body return; it is called if the owner answers before the upload is done.
func newForwardRequest(req *http.Request, scheme, clientAddr string, unblock func()) *forwardRequest {
	fr := &forwardRequest{req: req, scheme: scheme, clientAddr: clientAddr}
	if req.Body != nil && req.Body != http.NoBody {
		fr.body = &forwardBody{ReadCloser: req.Body, unblock: unblock}
		req.Body = fr.body
	}
	return fr
}

func (fr *forwardRequest) uploaded() int64 {
	if fr.body == nil {
		return 0
	}
	return fr.body.n.Load()
}

// forwardBody counts a visitor's request body and notes when it was read to the
// end.
type forwardBody struct {
	io.ReadCloser
	unblock func()
	n       atomic.Int64
	eof     atomic.Bool
}

func (b *forwardBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n.Add(int64(n))
	if err == io.EOF {
		b.eof.Store(true)
	}
	return n, err
}

// attemptBody is the body given to the transport for one attempt. The transport
// closes it on every failure, which must not spoil an unread body for a retry,
// and also to interrupt an upload the owner no longer wants.
type attemptBody struct {
	*forwardBody
	mu              sync.Mutex
	started, closed bool
}

func (b *attemptBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return 0, http.ErrBodyReadAfterClose
	}
	b.started = true
	b.mu.Unlock()
	return b.forwardBody.Read(p)
}

func (b *attemptBody) Close() error {
	b.mu.Lock()
	interrupt := b.started && !b.closed && !b.eof.Load()
	b.closed = true
	b.mu.Unlock()
	if interrupt {
		b.unblock()
	}
	return nil
}

// RoundTrip sends one request to the owning edge over a pooled connection. The
// request body is still unread when the error is errForwardLegacyPeer or a
// *forwardDialError.
func (f *dialForwarder) RoundTrip(ctx context.Context, edgeID string, fr *forwardRequest) (*http.Response, error) {
	lctx, cancel := context.WithTimeout(ctx, f.timeout)
	addr, ok, err := f.lookupEdgeAddr(lctx, edgeID)
	cancel()
	if err != nil {
		return nil, &forwardDialError{fmt.Errorf("server: forward: resolve edge %q: %w", edgeID, err)}
	}
	if !ok {
		return nil, &forwardDialError{fmt.Errorf("server: forward: edge %q has no forwarding address", edgeID)}
	}
	if f.isLegacyPeer(addr) {
		return nil, errForwardLegacyPeer
	}

	out := fr.req.Clone(ctx)
	out.RequestURI = ""
	out.URL.Scheme = "https"
	out.URL.Host = addr // selects the pooled connection; out.Host stays the tunnel's
	out.Close = false
	out.TransferEncoding = nil
	removeHopByHopHeaders(out.Header)
	out.Header.Set(forwardAddrHeader, fr.clientAddr)
	out.Header.Set(forwardSchemeHeader, fr.scheme)
	if _, set := out.Header["User-Agent"]; !set {
		out.Header.Set("User-Agent", "") // keep net/http from adding its own
	}
	out.Body = nil // lets the transport retry on a fresh connection
	if fr.body != nil {
		out.Body = &attemptBody{forwardBody: fr.body}
	}

	resp, err := f.pool.RoundTrip(out)
	if err != nil {
		var dialErr *forwardDialError
		if errors.As(err, &dialErr) {
			f.invalidateEdge(edgeID)
		}
		return nil, err
	}
	return resp, nil
}

func (f *dialForwarder) Close() { f.pool.CloseIdleConnections() }

// forwardRoundTrip relays one request to the owning edge, retrying ONCE after a
// fresh registry lookup if that edge could not be reached.
func (s *Server) forwardRoundTrip(ctx context.Context, edgeID, host string, fr *forwardRequest) (*http.Response, error) {
	resp, err := s.fwd.RoundTrip(ctx, edgeID, fr)
	var dialErr *forwardDialError
	if err == nil || !errors.As(err, &dialErr) {
		return resp, err
	}
	lctx, cancel := context.WithTimeout(ctx, forwardDialTimeout)
	defer cancel()
	b, ok, lerr := s.reg.Lookup(lctx, Route{Host: host})
	if lerr != nil || !ok || b.EdgeID == s.cfg.EdgeID || b.EdgeID == edgeID {
		return nil, err
	}
	return s.fwd.RoundTrip(ctx, b.EdgeID, fr)
}

// countForwardError records why a pooled request failed, ignoring visitors who
// went away before the answer arrived.
func (s *Server) countForwardError(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	label := "forward_bad_response"
	var dialErr *forwardDialError
	if errors.As(err, &dialErr) {
		label = "forward_dial"
	}
	s.metrics.Errors.WithLabelValues(label).Inc()
}

// forwardHTTPPooled relays one HTTP/1.1 request over the pool and reports
// whether the visitor's connection can serve another request. A returned error
// is always errForwardLegacyPeer, with nothing written or read yet.
func (s *Server) forwardHTTPPooled(conn net.Conn, req *http.Request, edgeID, host, scheme string) (keepAlive bool, err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fr := newForwardRequest(req, scheme, conn.RemoteAddr().String(), func() {
		// Fail the pending read but keep the connection writable, so the
		// visitor still receives the answer.
		_ = conn.SetReadDeadline(time.Unix(1, 0))
	})
	resp, err := s.forwardRoundTrip(ctx, edgeID, host, fr)
	if errors.Is(err, errForwardLegacyPeer) {
		return false, err
	}
	defer func() {
		// A partly read body leaves the connection unusable. Closing the body
		// waits for any read in progress, so the caller can recycle its buffer.
		if fr.body != nil && !fr.body.eof.Load() {
			keepAlive = false
			_ = conn.SetReadDeadline(time.Unix(1, 0))
			_ = fr.body.Close()
		}
	}()
	if err != nil {
		s.countForwardError(ctx, err)
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
		return false, nil
	}
	defer func() { _ = resp.Body.Close() }()

	s.metrics.Forwards.WithLabelValues("out").Inc()
	removeHopByHopHeaders(resp.Header)
	s.setAltSvc(resp.Header)
	respBody := countBody(resp.Body, nil)
	resp.Body = respBody
	resp.Proto, resp.ProtoMajor, resp.ProtoMinor = "HTTP/1.1", 1, 1
	resp.Request = req
	resp.Close = req.Close
	if resp.ContentLength < 0 {
		resp.TransferEncoding = []string{"chunked"}
	}
	werr := writeBufferedResponse(conn, resp)
	s.metrics.countBytes(fr.uploaded(), respBody.n)
	return werr == nil && !req.Close, nil
}

// --- receiving side ---

// forwardPoolServer serves HTTP/2 on inter-edge connections that serveForward
// has already authenticated.
type forwardPoolServer struct {
	srv *http.Server
	ln  *connListener
}

func (s *Server) newForwardPoolServer(addr net.Addr) *forwardPoolServer {
	return &forwardPoolServer{
		ln: &connListener{conns: make(chan net.Conn), done: make(chan struct{}), addr: addr},
		srv: &http.Server{
			Handler:           http.HandlerFunc(s.serveForwardedRequest),
			ReadHeaderTimeout: forwardHandshakeTimeout,
			ErrorLog:          slog.NewLogLogger(s.log.Handler(), slog.LevelDebug),
			HTTP2: &http.HTTP2Config{
				MaxConcurrentStreams: forwardPoolStreams,
				// The largest windows net/http accepts, so an upload is not
				// throttled by the round trip between regions.
				MaxReceiveBufferPerConnection: 4<<20 - 1,
				MaxReceiveBufferPerStream:     4<<20 - 1,
				SendPingTimeout:               forwardPingInterval,
				PingTimeout:                   forwardPingTimeout,
			},
		},
	}
}

// serveForwardedRequest serves one pooled request from an authenticated peer
// edge as if the visitor had connected here.
func (s *Server) serveForwardedRequest(w http.ResponseWriter, r *http.Request) {
	clientAddr, scheme := r.Header.Get(forwardAddrHeader), r.Header.Get(forwardSchemeHeader)
	r.Header.Del(forwardAddrHeader)
	r.Header.Del(forwardSchemeHeader)
	if _, err := netip.ParseAddrPort(clientAddr); err != nil || (scheme != "http" && scheme != "https") {
		s.metrics.Errors.WithLabelValues("forward_proto").Inc()
		http.Error(w, "400 bad forward header", http.StatusBadRequest)
		return
	}
	r.RemoteAddr = clientAddr
	s.metrics.Forwards.WithLabelValues("in").Inc()
	s.routeRequest(w, r, scheme, true)
}

// connListener is a net.Listener fed with already-accepted connections.
type connListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
	addr  net.Addr
}

// serve hands c to the server, or closes it if the server is shutting down.
func (l *connListener) serve(c *tls.Conn) {
	select {
	case l.conns <- c:
	case <-l.done:
		_ = c.Close()
	}
}

func (l *connListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *connListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *connListener) Addr() net.Addr { return l.addr }
