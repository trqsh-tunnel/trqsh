package server

import (
	"bufio"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trqsh-uz/trqsh/internal/platform"
	"golang.org/x/net/http2"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

const (
	httpIdleTimeout   = 75 * time.Second
	openStreamTimeout = 10 * time.Second
)

var (
	bufioReaderPool = sync.Pool{
		New: func() any { return bufio.NewReaderSize(nil, 32<<10) },
	}
	bufioWriterPool = sync.Pool{
		New: func() any { return bufio.NewWriterSize(nil, 32<<10) },
	}
	reqIDPrefix = randSubdomain(6) + "_"
	reqIDSeq    atomic.Uint64
)

func getBufioReader(r io.Reader) *bufio.Reader {
	br := bufioReaderPool.Get().(*bufio.Reader)
	br.Reset(r)
	return br
}

func putBufioReader(br *bufio.Reader) {
	br.Reset(nil)
	bufioReaderPool.Put(br)
}

func getBufioWriter(w io.Writer) *bufio.Writer {
	bw := bufioWriterPool.Get().(*bufio.Writer)
	bw.Reset(w)
	return bw
}

func putBufioWriter(bw *bufio.Writer) {
	bw.Reset(nil)
	bufioWriterPool.Put(bw)
}

func (s *Server) startHTTP(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("server: http listen %s: %w", s.cfg.HTTPAddr, err)
	}
	s.httpLn = ln
	s.log.Info("http ingress up", "addr", s.cfg.HTTPAddr)
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.acceptHTTP(ctx, ln, "http") }()
	return nil
}

func (s *Server) startHTTPS(ctx context.Context) error {
	raw, err := net.Listen("tcp", s.cfg.HTTPSAddr)
	if err != nil {
		return fmt.Errorf("server: https listen %s: %w", s.cfg.HTTPSAddr, err)
	}
	s.httpsLn = raw
	tlsConf := s.certs.TLSConfig()
	if s.cfg.EnableH2 {
		// Prefer h2, keep http/1.1 (and the acme-tls/1 challenge proto) after it.
		// Extended CONNECT stays off (x/net/http2 default), so browsers run
		// WebSockets over http/1.1 — see serveMaybeH2.
		tlsConf = tlsConf.Clone()
		tlsConf.NextProtos = append([]string{"h2"}, tlsConf.NextProtos...)
		//nolint:staticcheck // SA1019: ServeConn on a pre-handshaken conn has no net/http equivalent yet
		s.h2Server = &http2.Server{
			IdleTimeout:                  httpIdleTimeout,
			MaxConcurrentStreams:         1024,
			MaxReadFrameSize:             1 << 20,
			MaxUploadBufferPerConnection: 4 << 20,
			MaxUploadBufferPerStream:     1 << 20,
		}
	}
	s.log.Info("https ingress up", "addr", s.cfg.HTTPSAddr, "h2", s.cfg.EnableH2, "passthrough_hosts", len(s.cfg.Passthrough))
	s.wg.Add(1)
	// Always peek ClientHello SNI so both static TRQSH_TLS_PASSTHROUGH routes
	// and user TunnelType_TLS tunnels splice raw TLS without edge termination.
	go func() { defer s.wg.Done(); s.acceptHTTPSPassthrough(ctx, raw, tlsConf) }()
	return nil
}

func (s *Server) acceptHTTP(ctx context.Context, ln net.Listener, scheme string) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.serveIngressConn(ctx, c, scheme)
		}()
	}
}

func (s *Server) serveIngressConn(ctx context.Context, c net.Conn, scheme string) {
	if s.cfg.EnableH2 {
		s.serveMaybeH2(ctx, c, scheme)
	} else {
		s.serveHTTPConn(c, scheme)
	}
}

// serveMaybeH2 completes the TLS handshake and, when the client negotiated h2,
// serves the connection with the shared multiplexed handler (routeHTTPS);
// otherwise it hands off to the unchanged HTTP/1.1 path. Only reached when
// TRQSH_ENABLE_H2 is set. WebSockets always land on the HTTP/1.1 path: the h2
// server does not advertise Extended CONNECT (RFC 8441), so browsers open
// WebSockets over http/1.1 — the same well-worn pattern as nginx.
func (s *Server) serveMaybeH2(ctx context.Context, c net.Conn, scheme string) {
	tc, ok := c.(*tls.Conn)
	if !ok {
		s.serveHTTPConn(c, scheme) // plain HTTP listener: no ALPN, always h1.1
		return
	}
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := tc.HandshakeContext(hctx)
	cancel()
	if err != nil {
		_ = c.Close()
		return
	}
	if tc.ConnectionState().NegotiatedProtocol == "h2" {
		defer func() { _ = c.Close() }()
		//nolint:staticcheck // SA1019: see h2Server in startHTTPS
		s.h2Server.ServeConn(tc, &http2.ServeConnOpts{
			Context: ctx,
			Handler: http.HandlerFunc(s.routeHTTPS),
		})
		return
	}
	s.serveHTTPConn(tc, scheme) // handshake already done; h1.1 path unchanged
}

// serveHTTPConn proxies HTTP over a public connection: it parses each request,
// routes by Host, opens a fresh data stream to the owning agent, and forwards
// the request/response. Upgrades (websockets) switch to a raw bidirectional weld.
func (s *Server) serveHTTPConn(conn net.Conn, scheme string) {
	defer func() { _ = conn.Close() }()
	br := getBufioReader(conn)
	defer putBufioReader(br)

	authFailures := 0

	for {
		_ = conn.SetReadDeadline(time.Now().Add(httpIdleTimeout))
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Time{})

		host := hostOnly(req.Host)

		// A passthrough host's TLS belongs to its own backend; plain HTTP only
		// ever needs sending there.
		if _, ok := s.passthroughFor(host); ok {
			if scheme == "http" {
				redirectToHTTPS(conn, host, req)
			} else {
				writeHTTPResponse(conn, http.StatusMisdirectedRequest, "Misdirected Request", "text/plain", "421 misdirected request\n")
			}
			return
		}

		// Force HTTPS for our own control-plane hosts (marketing site, dashboard,
		// API) so a fresh device that typed "trqsh.uz" never stays on an insecure
		// http:// connection. Tunnels keep serving both schemes as before. Certs
		// use ACME DNS-01, so nothing needs answering over plain HTTP.
		if scheme == "http" && s.reservedUpstream(host) != "" {
			redirectToHTTPS(conn, host, req)
			return
		}

		// Platform hosts take precedence even over legacy tunnel reservations.
		if s.isPlatformHost(host) {
			if up := s.reservedUpstream(host); up != "" {
				if s.proxyToUpstream(conn, req, scheme, up) {
					continue
				}
				return
			}
			writeHTTPResponse(conn, http.StatusNotFound, "Not Found", "text/plain", "404 not found\n")
			return
		}
		bt := s.hub.LookupHost(host)
		if bt == nil {
			// Reserved control-plane hosts (apex/www → site, app → dashboard,
			// api → API) are reverse-proxied; anything else gets the branded 404.
			if up := s.reservedUpstream(host); up != "" {
				if s.proxyToUpstream(conn, req, scheme, up) {
					continue
				}
				return
			}
			// Cross-edge fallback: the tunnel may be homed on another edge. Relay to
			// the owning edge instead of 404ing. A connection that
			// itself arrived over the inter-edge hop is never forwarded again — the
			// single-hop guard (a *forwardedConn) 404s locally instead of looping.
			if s.forwardingEnabled() {
				if _, isFwd := conn.(*forwardedConn); !isFwd {
					if handled, keepAlive := s.forwardHTTP(conn, br, req, host, scheme); handled {
						if keepAlive {
							continue
						}
						return
					}
				}
			}
			s.metrics.Errors.WithLabelValues("no_route").Inc()
			writeHTTPResponse(conn, http.StatusNotFound, "Not Found", "text/html; charset=utf-8", branded404(host))
			return
		}
		if bt.ttype == proto.TunnelType_TLS {
			if scheme == "http" {
				redirectToHTTPS(conn, host, req)
			} else {
				writeHTTPResponse(conn, http.StatusMisdirectedRequest, "Misdirected Request", "text/plain", "421 misdirected request\n")
			}
			return
		}
		if !bt.allowsRemote(conn.RemoteAddr().String()) {
			s.metrics.Errors.WithLabelValues("ip_denied").Inc()
			writeHTTPResponse(conn, http.StatusForbidden, "Forbidden", "text/plain", "403 forbidden\n")
			return
		}
		if !bt.limiter.allow() {
			s.metrics.Errors.WithLabelValues("rate_limited").Inc()
			_, _ = io.WriteString(conn, "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 1\r\nContent-Type: text/plain\r\nContent-Length: 22\r\nConnection: close\r\n\r\n429 too many requests\n")
			return
		}
		if !checkBasicAuth(req, bt.options) {
			authFailures++
			s.metrics.Errors.WithLabelValues("basic_auth_failed").Inc()
			// Throttle credential brute-forcing on this connection: each failure
			// costs an escalating delay, and after a handful we drop the connection
			// so the attacker must pay a fresh TCP+TLS handshake to keep guessing.
			// A legitimate browser sees at most one small delay (its first,
			// credential-less probe) before it sends the password.
			time.Sleep(basicAuthDelay(authFailures))
			writeUnauthorized(conn)
			if authFailures >= maxBasicAuthFailures {
				return
			}
			// keep the connection open for a retry with credentials
			continue
		}

		s.metrics.Requests.WithLabelValues(scheme).Inc()
		s.metrics.StreamsOpened.WithLabelValues(scheme).Inc()

		rid := newRequestID()
		if hh := bt.options["host_header"]; hh != "" {
			req.Host = hh
		}
		req.Header.Set("X-Forwarded-Proto", scheme)
		req.Header.Set("X-Forwarded-Host", host)
		req.Header.Set("X-Request-Id", rid)
		// The edge is the first trusted hop: overwrite the client-supplied
		// forwarding headers with the true peer address so a public client
		// can't spoof its source IP to the tunneled app (bypassing that app's
		// IP allowlist or poisoning its logs). conn.RemoteAddr is the real
		// client even across an inter-edge hop (forwardedConn.RemoteAddr).
		setForwardedIP(req.Header, conn.RemoteAddr().String())

		if isUpgrade(req) {
			init := &proto.StreamInit{
				ClientTunnelId: bt.clientTunnelID,
				RemoteAddr:     conn.RemoteAddr().String(),
				Proto:          scheme,
				Meta:           map[string]string{"host": host, "request_id": rid},
			}
			octx, ocancel := context.WithTimeout(context.Background(), openStreamTimeout)
			st, err := bt.session.openDataStreamRaw(octx)
			ocancel()
			if err != nil {
				s.metrics.Errors.WithLabelValues("open_stream").Inc()
				writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
				return
			}
			sbw := getBufioWriter(st)
			werr := proto.WriteStreamInit(sbw, init)
			if werr == nil {
				werr = req.Write(sbw)
			}
			if werr == nil {
				werr = sbw.Flush()
			}
			putBufioWriter(sbw)
			if werr != nil {
				_ = st.Close()
				return
			}
			up, down := rawJoin(conn, br, st)
			// A forwardedConn's bytes were already counted once by the relaying edge
			// as they crossed its hop (forward.go's forwardHTTP, after its own
			// rawJoin) — don't double-count the same bytes again here. Usage/billing
			// is unaffected: only the edge that actually owns bt (this one, on the
			// receiving side of a hop) has an accountID to attribute it to, so
			// usage.record is correctly called exactly once regardless.
			if _, isFwd := conn.(*forwardedConn); !isFwd {
				s.metrics.countBytes(up, down)
			}
			s.recordUsage(bt, up, down, 1)
			return
		}

		octx, ocancel := context.WithTimeout(context.Background(), openStreamTimeout)
		st, err := bt.session.openDataStreamRaw(octx)
		ocancel()
		if err != nil {
			s.metrics.Errors.WithLabelValues("open_stream").Inc()
			writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 tunnel unreachable\n")
			return
		}

		requestBody := countBody(req.Body)
		req.Body = requestBody
		var (
			resp        *http.Response
			sbr         *bufio.Reader
			clientClose bool
		)
		if bt.session.supportsBinaryHTTP {
			init := &proto.StreamInit{
				ClientTunnelId: bt.clientTunnelID,
				RemoteAddr:     conn.RemoteAddr().String(),
				Proto:          proto.FeatureBinaryHTTP,
				Meta:           map[string]string{"host": host, "request_id": rid, "scheme": scheme},
			}
			reqMeta := &proto.HTTPRequestMeta{
				Method:        req.Method,
				RequestURI:    req.URL.RequestURI(),
				Host:          req.Host,
				ContentLength: req.ContentLength,
				Headers:       req.Header,
			}
			if err := proto.WriteStreamInitAndHTTPRequest(st, init, reqMeta); err != nil {
				s.recordUsage(bt, requestBody.n, 0, 1)
				_ = st.Close()
				return
			}
			if req.ContentLength != 0 && req.Body != nil && req.Body != http.NoBody {
				if _, err := copyPooled(st, requestBody); err != nil {
					s.recordUsage(bt, requestBody.n, 0, 1)
					_ = st.Close()
					return
				}
				closeWrite(st)
			}
			sbr = getBufioReader(st)
			respMeta, rerr := proto.ReadHTTPResponseMeta(sbr)
			if rerr != nil {
				putBufioReader(sbr)
				s.recordUsage(bt, requestBody.n, 0, 1)
				_ = st.Close()
				s.metrics.Errors.WithLabelValues("bad_response").Inc()
				writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 bad upstream response\n")
				return
			}
			var bodyReader io.Reader = sbr
			if req.Method == http.MethodHead || respMeta.StatusCode == http.StatusNoContent || respMeta.StatusCode == http.StatusNotModified || (respMeta.StatusCode >= 100 && respMeta.StatusCode < 200) {
				bodyReader = http.NoBody
			} else if respMeta.ContentLength >= 0 {
				bodyReader = io.LimitReader(sbr, respMeta.ContentLength)
			}
			if respMeta.Headers == nil {
				respMeta.Headers = make(http.Header)
			}
			resp = &http.Response{
				StatusCode:    respMeta.StatusCode,
				Proto:         "HTTP/1.1",
				ProtoMajor:    1,
				ProtoMinor:    1,
				Header:        respMeta.Headers,
				ContentLength: respMeta.ContentLength,
				Body:          io.NopCloser(bodyReader),
				Request:       req,
			}
			if respMeta.ContentLength < 0 && bodyReader != http.NoBody {
				resp.TransferEncoding = []string{"chunked"}
			}
			clientClose = req.Close
		} else {
			init := &proto.StreamInit{
				ClientTunnelId: bt.clientTunnelID,
				RemoteAddr:     conn.RemoteAddr().String(),
				Proto:          scheme,
				Meta:           map[string]string{"host": host, "request_id": rid},
			}
			sbw := getBufioWriter(st)
			werr := proto.WriteStreamInit(sbw, init)
			if werr == nil {
				werr = req.Write(sbw)
			}
			if werr == nil {
				werr = sbw.Flush()
			}
			putBufioWriter(sbw)
			if werr != nil {
				s.recordUsage(bt, requestBody.n, 0, 1)
				_ = st.Close()
				return
			}
			sbr = getBufioReader(st)
			resp, err = http.ReadResponse(sbr, req)
			if err != nil {
				putBufioReader(sbr)
				s.recordUsage(bt, requestBody.n, 0, 1)
				_ = st.Close()
				s.metrics.Errors.WithLabelValues("bad_response").Inc()
				writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 bad upstream response\n")
				return
			}
			clientClose = req.Close || resp.Close
		}

		// Advertise HTTP/3 so the browser upgrades subsequent requests off this
		// HOL-blocking HTTP/1.1 connection (no-op when h3 is disabled).
		s.setAltSvc(resp.Header)
		responseBody := countBody(resp.Body)
		resp.Body = responseBody
		writeErr := writeBufferedResponse(conn, resp)
		s.recordUsage(bt, requestBody.n, responseBody.n, 1)
		_ = resp.Body.Close()
		putBufioReader(sbr)
		_ = st.Close()
		if writeErr != nil {
			return
		}

		if clientClose {
			return
		}
	}
}

// flushBeforeRead pushes out everything written so far before each read that may
// block waiting for the tunneled app.
type flushBeforeRead struct {
	io.ReadCloser
	flush func() error
}

func (f *flushBeforeRead) Read(p []byte) (int, error) {
	if err := f.flush(); err != nil {
		return 0, err
	}
	return f.ReadCloser.Read(p)
}

// writeBufferedResponse writes resp to an HTTP/1.1 client through a pooled
// buffer. Responses that may be produced over time are flushed as they arrive.
func writeBufferedResponse(conn net.Conn, resp *http.Response) error {
	bw := getBufioWriter(conn)
	defer putBufioWriter(bw)
	if resp.Body != nil && shouldFlushResponse(resp) {
		resp.Body = &flushBeforeRead{ReadCloser: resp.Body, flush: bw.Flush}
	}
	if err := resp.Write(bw); err != nil {
		return err
	}
	return bw.Flush()
}

// redirectToHTTPS writes a 301 pointing at the same host+path over HTTPS.
func redirectToHTTPS(conn net.Conn, host string, req *http.Request) {
	target := "https://" + host + req.URL.RequestURI()
	body := "Redirecting to " + target + "\n"
	_, _ = fmt.Fprintf(conn, "HTTP/1.1 301 Moved Permanently\r\n"+
		"Location: %s\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Length: %d\r\n"+
		"Connection: close\r\n\r\n%s", target, len(body), body)
}

func hostOnly(hostport string) string {
	h := strings.ToLower(strings.TrimSpace(hostport))
	if strings.Contains(h, ":") {
		if host, _, err := net.SplitHostPort(h); err == nil {
			return strings.TrimSuffix(host, ".")
		}
	}
	return strings.TrimSuffix(h, ".")
}

func (s *Server) isPlatformHost(host string) bool {
	return platform.ReservedHost(hostOnly(host), s.cfg.BaseDomain)
}

func setForwardedIP(h http.Header, remote string) {
	ip := remote
	if host, _, err := net.SplitHostPort(remote); err == nil {
		ip = host
	}
	h.Del("Forwarded")
	h.Del("X-Forwarded-For")
	h.Del("X-Real-IP")
	if ip != "" {
		h.Set("X-Forwarded-For", ip)
		h.Set("X-Real-IP", ip)
	}
}

type countingBody struct {
	io.ReadCloser
	n int64
}

func countBody(body io.ReadCloser) *countingBody {
	if body == nil {
		body = http.NoBody
	}
	return &countingBody{ReadCloser: body}
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.n += int64(n)
	return n, err
}

// reservedUpstream returns the internal upstream for a reserved control-plane
// host (apex/www → site, app + qr → dashboard, api + approve → API), or "" if
// the host is not reserved or its upstream isn't configured.
func (s *Server) reservedUpstream(host string) string {
	base := strings.ToLower(s.cfg.BaseDomain)
	switch host {
	case base, "www." + base:
		return s.cfg.SiteUpstream
	case "app." + base, "qr." + base:
		// qr.<base> (the /qr remote-control pairing link) is served by the same
		// dashboard deployment as app.<base> — web/dashboard/middleware.ts tells
		// the two apart by Host header and rewrites qr.<base>'s bare path to the
		// viewer page.
		return s.cfg.AppUpstream
	case "api." + base, "approve." + base:
		// The admin console (approve.<base>) is served by the API itself, on the
		// same origin as its /v1/admin/* endpoints.
		return s.cfg.APIUpstream
	}
	return ""
}

// newReverseProxyClient builds the shared client for the reserved-host reverse
// proxy. This is 1:1 edge→internal-service traffic (site/dashboard/api), so the
// pool raises MaxIdleConnsPerHost well above Go's default of 2 to keep upstream
// connections warm instead of dialing fresh per request. Compression is disabled
// so the edge forwards the client's Accept-Encoding and the upstream's
// Content-Encoding transparently (no auto-gzip/decompress). Redirects are handled
// by the browser, not followed here.
func newReverseProxyClient() *http.Client {
	t := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          256,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: httpIdleTimeout,
		ExpectContinueTimeout: 1 * time.Second,
		DisableCompression:    true,
	}
	return &http.Client{
		Transport:     t,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// hopByHopHeaders are stripped from the outbound request before it is handed to
// the pooled Transport. Leaving them in place (Connection especially) would fight
// http.Transport's own keep-alive/pooling — e.g. a forwarded "Connection: close"
// pins one upstream connection per request, defeating the pool.
var hopByHopHeaders = []string{
	"Connection",
	"Proxy-Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

func removeHopByHopHeaders(h http.Header) {
	// Anything named by a Connection header is itself hop-by-hop; drop those first.
	for _, f := range h["Connection"] {
		for _, sf := range strings.Split(f, ",") {
			if sf = strings.TrimSpace(sf); sf != "" {
				h.Del(sf)
			}
		}
	}
	for _, k := range hopByHopHeaders {
		h.Del(k)
	}
}

// proxyToUpstream reverse-proxies one request to an internal upstream and writes
// the response back to conn. It returns true if the client (public-side)
// connection may be reused (HTTP keep-alive) — a separate concern from the pooled
// upstream connection, which s.proxyClient reuses across requests.
func (s *Server) proxyToUpstream(conn net.Conn, req *http.Request, scheme, upstream string) bool {
	u, err := url.Parse(upstream)
	if err != nil || u.Host == "" {
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", "502 upstream misconfigured\n")
		return false
	}

	// Build the outbound request. The inbound req came from http.ReadRequest in
	// origin form, so its URL carries only Path/RawQuery and RequestURI is set —
	// both must be fixed for a client request. Cloning preserves req.Host (sent to
	// the upstream) and the header set; hop-by-hop headers are then stripped so the
	// pool can reuse connections.
	outReq := req.Clone(context.Background())
	outReq.RequestURI = ""
	outReq.URL.Scheme = u.Scheme
	outReq.URL.Host = u.Host
	removeHopByHopHeaders(outReq.Header)

	outReq.Header.Set("X-Forwarded-Proto", scheme)
	outReq.Header.Set("X-Forwarded-Host", req.Host)
	// Overwrite (not append) XFF with the true peer IP: the edge is the first
	// public hop, so any inbound XFF is client-supplied and untrusted. Downstream
	// clientIP() (TRQSH_TRUST_PROXY) reads the first element, so without this every
	// client collapses to the Docker-bridge IP and shares one rate-limit bucket.
	setForwardedIP(outReq.Header, conn.RemoteAddr().String())

	resp, err := s.proxyClient.Do(outReq)
	if err != nil {
		// A dial failure never reached the upstream; anything later (bad/truncated
		// response, timeout after connect) is a response error. Preserve the labels
		// the manual dial+read path used.
		label, msg := "upstream_bad_response", "502 upstream bad response\n"
		var netErr *net.OpError
		if errors.As(err, &netErr) && netErr.Op == "dial" {
			label, msg = "upstream_unreachable", "502 upstream unreachable\n"
		}
		s.metrics.Errors.WithLabelValues(label).Inc()
		writeHTTPResponse(conn, http.StatusBadGateway, "Bad Gateway", "text/plain", msg)
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if scheme == "https" {
		// Reserved control-plane hosts (site/dashboard/api) are always served
		// over TLS; tell browsers to remember that for a year.
		resp.Header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	keepAlive := !req.Close && !resp.Close
	s.setAltSvc(resp.Header)
	if err := resp.Write(conn); err != nil {
		return false
	}
	s.metrics.Requests.WithLabelValues(scheme).Inc()
	return keepAlive
}

func isUpgrade(req *http.Request) bool {
	for _, v := range req.Header.Values("Connection") {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
				return true
			}
		}
	}
	return false
}

// checkBasicAuth enforces the "basic_auth" tunnel option ("user:pass"), if set.
func checkBasicAuth(req *http.Request, options map[string]string) bool {
	want := options["basic_auth"]
	if want == "" {
		return true
	}
	const prefix = "Basic "
	h := req.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return false
	}
	dec, err := base64.StdEncoding.DecodeString(h[len(prefix):])
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(dec, []byte(want)) == 1
}

// maxBasicAuthFailures caps failed --basic-auth attempts on one connection
// before the edge drops it, forcing a fresh TCP+TLS handshake to keep guessing.
const maxBasicAuthFailures = 10

// basicAuthDelay returns the throttle applied after the nth failed basic-auth
// attempt on a connection: it grows with each failure and is capped, so a single
// mistyped password barely registers while an automated brute-force crawls.
func basicAuthDelay(failures int) time.Duration {
	d := time.Duration(failures) * 250 * time.Millisecond
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

// writeUnauthorized sends the 401 challenge for a --basic-auth protected
// tunnel. Unlike writeHTTPResponse, it sets WWW-Authenticate so browsers
// actually show their native credential prompt (without it, a 401 with no
// challenge header is just an error page — the user has no way to enter
// credentials), and it keeps the connection alive so the caller's retry loop
// can read the follow-up request with credentials on the same connection
// instead of forcing a fresh TCP/TLS handshake.
func writeUnauthorized(conn net.Conn) {
	const body = "401 unauthorized\n"
	_, _ = fmt.Fprintf(conn, "HTTP/1.1 401 Unauthorized\r\n"+
		"WWW-Authenticate: Basic realm=\"trqsh\"\r\n"+
		"Content-Type: text/plain\r\n"+
		"Content-Length: %d\r\n"+
		"Connection: keep-alive\r\n\r\n%s", len(body), body)
}

func newRequestID() string {
	return "req_" + reqIDPrefix + strconv.FormatUint(reqIDSeq.Add(1), 36)
}
