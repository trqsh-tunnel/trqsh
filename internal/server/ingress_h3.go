package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	quic "github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

// h3Ingress is the optional HTTP/3 (QUIC) public ingress. It serves the SAME
// routing as the HTTP/1.1 ingress (serveHTTPConn) — reserved-host reverse proxy,
// tunnel weld, branded 404 — but over QUIC, so a browser can multiplex many
// concurrent requests on one connection without HTTP/1.1 head-of-line blocking
// (the pain when tunneling dev servers like Vite that fan a single page out into
// hundreds of small module requests, all queued behind the browser's ~6
// per-host HTTP/1.1 connections). It is enabled only when TRQSH_H3_ADDR is set;
// the TCP HTTP/1.1 ingress is unchanged and remains the bootstrap over which
// browsers discover h3 via the Alt-Svc header.
//
// WebSockets/upgrades are intentionally NOT offered over h3 here: HTTP/3 carries
// them via Extended CONNECT (RFC 9220), which a server must opt into with
// SETTINGS_ENABLE_CONNECT_PROTOCOL. Leaving it off means browsers keep doing
// WebSockets over the TCP h1.1 path and use h3 only for ordinary
// request/response — exactly the traffic that suffers from HOL blocking.
type h3Ingress struct {
	srv    *http3.Server
	conn   net.PacketConn
	addr   net.Addr
	altSvc string // value advertised in the Alt-Svc header, e.g. `h3=":443"; ma=86400`
}

// close shuts the HTTP/3 server (stops accepting, closes active conns) and then
// its UDP socket.
func (h *h3Ingress) close() error {
	var err error
	if h.srv != nil {
		err = h.srv.Close()
	}
	if h.conn != nil {
		if cerr := h.conn.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// startH3 brings up the HTTP/3 ingress on TRQSH_H3_ADDR (UDP). The caller treats
// a returned error as non-fatal (logs it and keeps serving HTTP/1.1).
func (s *Server) startH3(ctx context.Context) error {
	udpAddr, err := net.ResolveUDPAddr("udp", s.cfg.H3Addr)
	if err != nil {
		return fmt.Errorf("server: resolve TRQSH_H3_ADDR %q: %w", s.cfg.H3Addr, err)
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("server: h3 udp listen %s: %w", s.cfg.H3Addr, err)
	}
	// Request 7.5 MiB UDP socket buffers so bursty HTTP/3 traffic doesn't drop
	// packets under Linux's ~212 KiB default.
	_ = conn.SetReadBuffer(7500 * 1024)
	_ = conn.SetWriteBuffer(7500 * 1024)

	// HTTP/3 requires TLS 1.3; reuse the same per-SNI certificates as the TCP
	// ingress. ConfigureTLSConfig forces ALPN to "h3".
	tlsConf := http3.ConfigureTLSConfig(&tls.Config{
		GetCertificate: s.certs.GetCertificate,
		MinVersion:     tls.VersionTLS13,
	})
	// The port browsers must actually dial for h3 — the bound port, unless a
	// public port is configured because an L4 map (Docker/firewall) redirects a
	// different public UDP port onto the bound one.
	advPort := portOf(conn.LocalAddr())
	if s.cfg.H3AdvertisePort > 0 {
		advPort = s.cfg.H3AdvertisePort
	}
	h3 := &http3.Server{
		TLSConfig:      tlsConf,
		Handler:        http.HandlerFunc(s.routeHTTPS),
		Port:           advPort,
		IdleTimeout:    httpIdleTimeout,
		MaxHeaderBytes: 1 << 20,
		QUICConfig: &quic.Config{
			KeepAlivePeriod:                15 * time.Second,
			MaxIdleTimeout:                 httpIdleTimeout,
			InitialStreamReceiveWindow:     1 << 20,  // 1 MiB
			MaxStreamReceiveWindow:         8 << 20,  // 8 MiB
			InitialConnectionReceiveWindow: 2 << 20,  // 2 MiB
			MaxConnectionReceiveWindow:     32 << 20, // 32 MiB
			MaxIncomingStreams:             1024,
			Allow0RTT:                      true,
		},
	}
	// Alt-Svc tells browsers (on their initial TCP/HTTP-1.1 connection) that the
	// same origin is reachable over HTTP/3 on this UDP port, so they upgrade
	// subsequent requests. ma is the advertisement's lifetime in seconds.
	altSvc := fmt.Sprintf(`h3=":%d"; ma=86400`, advPort)
	s.h3 = &h3Ingress{srv: h3, conn: conn, addr: conn.LocalAddr(), altSvc: altSvc}

	s.log.Info("http/3 ingress up", "addr", conn.LocalAddr().String())
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		// Serve returns once the server is Closed during drain (ctx already
		// canceled); only surface errors that happen while we still expected to
		// be serving.
		if err := h3.Serve(conn); err != nil && ctx.Err() == nil &&
			!errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			s.log.Warn("http/3 ingress stopped", "err", err)
		}
	}()
	return nil
}

// routeHTTPS is the shared HTTP/2 + HTTP/3 request handler. It mirrors
// serveHTTPConn's routing but writes through an http.ResponseWriter instead of a
// raw net.Conn, so it serves both the QUIC (h3) ingress and the h2 half of the
// TCP ingress. WebSockets never reach here — they stay on the HTTP/1.1 path.
func (s *Server) routeHTTPS(w http.ResponseWriter, r *http.Request) {
	s.routeRequest(w, r, "https", false) // h2 and h3 are both TLS-only
}

// routeRequest serves one request. forwarded marks a request relayed by a peer
// edge, which is never forwarded again: if the binding was stale it 404s here
// instead of looping between edges.
func (s *Server) routeRequest(w http.ResponseWriter, r *http.Request, scheme string, forwarded bool) {
	host := hostOnly(r.Host)
	if _, ok := s.passthroughFor(host); ok {
		// Its TLS is terminated by its own backend, never by the edge.
		misdirected(w, r, host, scheme)
		return
	}
	if s.isPlatformHost(host) {
		if up := s.reservedUpstream(host); up != "" {
			s.proxyToUpstreamH3(w, r, scheme, up)
			return
		}
		http.NotFound(w, r)
		return
	}

	bt := s.hub.LookupHost(host)
	if bt == nil {
		// Reserved control-plane hosts (apex/www → site, app → dashboard, api →
		// API) are reverse-proxied; anything else checks peer edges then 404s.
		if up := s.reservedUpstream(host); up != "" {
			s.proxyToUpstreamH3(w, r, scheme, up)
			return
		}
		if !forwarded && s.forwardingEnabled() && s.forwardHTTPSRequest(w, r, host, scheme) {
			return
		}
		s.metrics.Errors.WithLabelValues("no_route").Inc()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, branded404(host))
		return
	}
	if bt.ttype == proto.TunnelType_TLS {
		// TLS passthrough tunnels own their own TLS termination; tell coalesced
		// H2/H3 browsers to open a fresh connection with this host's SNI.
		misdirected(w, r, host, scheme)
		return
	}
	if !bt.allowsRemote(r.RemoteAddr) {
		s.metrics.Errors.WithLabelValues("ip_denied").Inc()
		http.Error(w, "403 forbidden", http.StatusForbidden)
		return
	}
	if !bt.limiter.allow() {
		s.metrics.Errors.WithLabelValues("rate_limited").Inc()
		w.Header().Set("Retry-After", "1")
		http.Error(w, "429 too many requests", http.StatusTooManyRequests)
		return
	}
	if !checkBasicAuth(r, bt.options) {
		if forwarded {
			// Slow down password guessing, as the HTTP/1.1 path does.
			time.Sleep(basicAuthDelay(1))
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="trqsh"`)
		http.Error(w, "401 unauthorized", http.StatusUnauthorized)
		return
	}

	s.metrics.Requests.WithLabelValues(scheme).Inc()
	s.metrics.StreamsOpened.WithLabelValues(scheme).Inc()

	rid := newRequestID()
	if hh := bt.options["host_header"]; hh != "" {
		r.Host = hh
	}
	r.Header.Set("X-Forwarded-Proto", scheme)
	r.Header.Set("X-Forwarded-Host", host)
	r.Header.Set("X-Request-Id", rid)
	setForwardedIP(r.Header, r.RemoteAddr)

	octx, ocancel := context.WithTimeout(r.Context(), openStreamTimeout)
	st, err := bt.session.openDataStreamRaw(octx)
	ocancel()
	if err != nil {
		s.metrics.Errors.WithLabelValues("open_stream").Inc()
		http.Error(w, "502 tunnel unreachable", http.StatusBadGateway)
		return
	}
	defer func() { _ = st.Close() }()

	s.recordUsage(bt, 0, 0, 1)
	r.Body = countBody(r.Body, func(n int64) { s.recordUsage(bt, n, 0, 0) })
	countOut := func(n int64) { s.recordUsage(bt, 0, n, 0) }

	if bt.session.supportsBinaryHTTP {
		// Binary HTTP framing: coalesce StreamInit + HTTPRequestMeta into a
		// single pooled write, stream raw request/response body bytes directly
		// without HTTP/1.1 text serialization or chunked framing overhead.
		init := &proto.StreamInit{
			ClientTunnelId: bt.clientTunnelID,
			RemoteAddr:     r.RemoteAddr,
			Proto:          proto.FeatureBinaryHTTP,
			Meta:           map[string]string{"host": host, "request_id": rid, "scheme": scheme},
		}
		reqMeta := &proto.HTTPRequestMeta{
			Method:        r.Method,
			RequestURI:    r.URL.RequestURI(),
			Host:          r.Host,
			ContentLength: r.ContentLength,
			Headers:       r.Header,
		}
		if err := proto.WriteStreamInitAndHTTPRequest(st, init, reqMeta); err != nil {
			http.Error(w, "502 tunnel write failed", http.StatusBadGateway)
			return
		}
		if r.ContentLength != 0 && r.Body != nil && r.Body != http.NoBody {
			if _, err := copyPooled(st, r.Body); err != nil {
				http.Error(w, "502 tunnel write failed", http.StatusBadGateway)
				return
			}
			closeWrite(st)
		}
		sbr := getBufioReader(st)
		defer putBufioReader(sbr)
		respMeta, err := proto.ReadHTTPResponseMeta(sbr)
		if err != nil {
			s.metrics.Errors.WithLabelValues("bad_response").Inc()
			http.Error(w, "502 bad upstream response", http.StatusBadGateway)
			return
		}
		if respMeta.Headers == nil {
			respMeta.Headers = make(http.Header)
		}
		removeHopByHopHeaders(respMeta.Headers)
		copyHeader(w.Header(), respMeta.Headers)
		if respMeta.ContentLength >= 0 && w.Header().Get("Content-Length") == "" {
			w.Header().Set("Content-Length", strconv.FormatInt(respMeta.ContentLength, 10))
		}
		s.setAltSvc(w.Header())
		w.WriteHeader(respMeta.StatusCode)
		if r.Method == http.MethodHead || respMeta.StatusCode == http.StatusNoContent || respMeta.StatusCode == http.StatusNotModified || (respMeta.StatusCode >= 100 && respMeta.StatusCode < 200) {
			return
		}
		var bodyReader io.Reader = sbr
		if respMeta.ContentLength >= 0 {
			bodyReader = io.LimitReader(sbr, respMeta.ContentLength)
		}
		_, err = copyWithFlush(w, metered(bodyReader, countOut), respMeta.ContentLength < 0 || shouldFlushHeaders(respMeta.Headers))
		abortIfBroken(err)
		return
	}

	// Legacy HTTP/1.1 data-stream path for older agents: still coalesce
	// StreamInit + HTTP request head through a 32 KiB buffered writer.
	init := &proto.StreamInit{
		ClientTunnelId: bt.clientTunnelID,
		RemoteAddr:     r.RemoteAddr,
		Proto:          scheme,
		Meta:           map[string]string{"host": host, "request_id": rid},
	}
	sbw := getBufioWriter(st)
	werr := proto.WriteStreamInit(sbw, init)
	if werr == nil {
		werr = r.Write(sbw)
	}
	if werr == nil {
		werr = sbw.Flush()
	}
	putBufioWriter(sbw)
	if werr != nil {
		http.Error(w, "502 tunnel write failed", http.StatusBadGateway)
		return
	}
	sbr := getBufioReader(st)
	defer putBufioReader(sbr)
	resp, err := http.ReadResponse(sbr, r)
	if err != nil {
		s.metrics.Errors.WithLabelValues("bad_response").Inc()
		http.Error(w, "502 bad upstream response", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	// Connection/Transfer-Encoding et al. are HTTP/1.x hop-by-hop headers and are
	// invalid over HTTP/2 and HTTP/3; strip them before relaying the response.
	removeHopByHopHeaders(resp.Header)
	copyHeader(w.Header(), resp.Header)
	s.setAltSvc(w.Header())
	w.WriteHeader(resp.StatusCode)
	_, err = copyWithFlush(w, metered(resp.Body, countOut), shouldFlushResponse(resp))
	abortIfBroken(err)
}

// misdirected answers a request for a host whose TLS the edge does not
// terminate: plain HTTP is sent to HTTPS, anything else must reconnect.
func misdirected(w http.ResponseWriter, r *http.Request, host, scheme string) {
	if scheme == "http" {
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently) // #nosec G710 -- host matched a configured or bound hostname, so this only switches it to HTTPS
		return
	}
	http.Error(w, "421 misdirected request", http.StatusMisdirectedRequest)
}

// proxyToUpstreamH3 reverse-proxies one h3 request to an internal reserved-host
// upstream (site/dashboard/api) and relays the response. It mirrors
// proxyToUpstream but writes through an http.ResponseWriter.
func (s *Server) proxyToUpstreamH3(w http.ResponseWriter, r *http.Request, scheme, upstream string) {
	u, err := url.Parse(upstream)
	if err != nil || u.Host == "" {
		http.Error(w, "502 upstream misconfigured", http.StatusBadGateway)
		return
	}

	outReq := r.Clone(r.Context())
	outReq.RequestURI = ""
	outReq.URL.Scheme = u.Scheme
	outReq.URL.Host = u.Host
	removeHopByHopHeaders(outReq.Header)
	outReq.Header.Set("X-Forwarded-Proto", scheme)
	outReq.Header.Set("X-Forwarded-Host", r.Host)
	// Overwrite XFF with the true peer IP: the edge is the first public hop, so
	// any inbound XFF is client-supplied and untrusted (matches proxyToUpstream).
	setForwardedIP(outReq.Header, r.RemoteAddr)

	resp, err := s.proxyClient.Do(outReq) // #nosec G704 -- upstream is a fixed reserved-host config value (site/dashboard/api, resolved via reservedUpstream), never user input, so this is not attacker-controllable SSRF
	if err != nil {
		label, msg := "upstream_bad_response", "502 upstream bad response"
		var netErr *net.OpError
		if errors.As(err, &netErr) && netErr.Op == "dial" {
			label, msg = "upstream_unreachable", "502 upstream unreachable"
		}
		s.metrics.Errors.WithLabelValues(label).Inc()
		http.Error(w, msg, http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if scheme == "https" {
		resp.Header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	removeHopByHopHeaders(resp.Header)
	copyHeader(w.Header(), resp.Header)
	s.setAltSvc(w.Header())
	w.WriteHeader(resp.StatusCode)
	s.metrics.Requests.WithLabelValues(scheme).Inc()
	_, err = copyWithFlush(w, resp.Body, shouldFlushResponse(resp))
	abortIfBroken(err)
}

// shouldFlushResponse reports whether a response must be relayed as it arrives.
// One of unknown length may be generated over time (streamed HTML, AI chat
// output, long polling), so buffering it would hide its first byte until the app
// finishes. Reads return everything already received, so a fast body is still
// written in large chunks.
func shouldFlushResponse(resp *http.Response) bool {
	return resp != nil && (resp.ContentLength < 0 || shouldFlushHeaders(resp.Header))
}

// shouldFlushHeaders reports whether the headers alone mark a streaming response
// (SSE, NDJSON, gRPC, multipart streams, or explicit X-Accel-Buffering: no),
// whatever its declared length.
func shouldFlushHeaders(h http.Header) bool {
	if h == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(h.Get("X-Accel-Buffering")), "no") {
		return true
	}
	ct := strings.ToLower(h.Get("Content-Type"))
	return strings.HasPrefix(ct, "text/event-stream") ||
		strings.HasPrefix(ct, "application/x-ndjson") ||
		strings.HasPrefix(ct, "application/grpc") ||
		strings.HasPrefix(ct, "multipart/x-mixed-replace")
}

type flushingWriter struct {
	dst   io.Writer
	flush func() error
}

func (f *flushingWriter) Write(p []byte) (int, error) {
	n, err := f.dst.Write(p)
	if n > 0 {
		_ = f.flush()
	}
	return n, err
}

// abortIfBroken resets the visitor's stream when a response could not be relayed
// to its end. Returning normally would finish it, and the visitor would take a
// cut-off page or download for a complete one.
func abortIfBroken(err error) {
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}

// copyWithFlush copies from src to w using a pooled 32 KiB buffer. When flush
// is true (see shouldFlushResponse), it flushes after every chunk so HTTP/2 and HTTP/3 frames are delivered immediately instead of
// sitting in response buffers.
func copyWithFlush(w http.ResponseWriter, src io.Reader, flush bool) (int64, error) {
	if !flush {
		return copyPooled(w, src)
	}
	rc := http.NewResponseController(w)
	_ = rc.Flush() // push headers immediately for streaming responses
	bp := copyBufPool.Get().(*[]byte)
	defer copyBufPool.Put(bp)
	return io.CopyBuffer(&flushingWriter{dst: w, flush: rc.Flush}, src, *bp)
}

// setAltSvc advertises the HTTP/3 endpoint on a response header when the h3
// ingress is up; a no-op otherwise. Called on both h1.1 responses (so browsers
// discover h3) and h3 responses (so the advertisement stays fresh).
func (s *Server) setAltSvc(h http.Header) {
	if s.h3 != nil && s.h3.altSvc != "" {
		h.Set("Alt-Svc", s.h3.altSvc)
	}
}

// copyHeader appends every value of src into dst.
func copyHeader(dst, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

// portOf extracts the numeric port from a net.Addr (0 if it can't be parsed).
func portOf(a net.Addr) int {
	if ua, ok := a.(*net.UDPAddr); ok {
		return ua.Port
	}
	if _, p, err := net.SplitHostPort(a.String()); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			return n
		}
	}
	return 0
}
