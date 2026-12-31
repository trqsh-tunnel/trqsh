package agent

import (
	"bufio"
	"compress/gzip"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent/inspect"
	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

const localDialTimeout = 10 * time.Second

var (
	agentCopyBufPool = sync.Pool{
		New: func() any {
			b := make([]byte, 32<<10)
			return &b
		},
	}
	agentBufioReaderPool = sync.Pool{
		New: func() any {
			return bufio.NewReaderSize(nil, 32<<10)
		},
	}
	agentBufioWriterPool = sync.Pool{
		New: func() any {
			return bufio.NewWriterSize(nil, 32<<10)
		},
	}
	agentGzipPool = sync.Pool{
		New: func() any {
			zw, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
			return zw
		},
	}
	agentUDPFramePool = sync.Pool{
		New: func() any {
			b := make([]byte, 0, 2048)
			return &b
		},
	}
)

// hopHeaders are per-connection headers that must not be forwarded across a
// proxy hop (RFC 7230 §6.1). They are stripped from the request handed to the
// pooled transport, which manages connection reuse itself.
var hopHeaders = []string{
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

func stripHopHeaders(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, tok := range strings.Split(v, ",") {
			if tok = strings.TrimSpace(tok); tok != "" {
				h.Del(tok)
			}
		}
	}
	for _, k := range hopHeaders {
		h.Del(k)
	}
}

// handleDataStream services one edge-initiated data stream: read its StreamInit,
// find the tunnel, and forward to the local service (teeing HTTP to the inspector).
func (a *Agent) handleDataStream(st tunnel.Stream) {
	defer func() { _ = st.Close() }()
	si, err := proto.ReadStreamInit(st)
	if err != nil {
		return
	}
	at := a.lookupTunnel(si.ClientTunnelId)
	if at == nil {
		return
	}
	at.metrics.connections.Add(1)

	switch strings.ToLower(si.Proto) {
	case proto.FeatureBinaryHTTP:
		a.forwardHTTPBinary(st, at, si)
	case "http", "https":
		a.forwardHTTP(st, at, si)
	case "udp":
		a.forwardUDP(st, at, si)
	default: // tcp, tls
		a.forwardRaw(st, at, si)
	}
}

func (a *Agent) forwardRaw(st tunnel.Stream, at *activeTunnel, si *proto.StreamInit) {
	local, err := net.DialTimeout("tcp", normalizeLocalAddr(at.spec.Addr), localDialTimeout)
	if err != nil {
		a.emit(Event{Type: "error", Err: "dial local " + at.spec.Addr + ": " + err.Error()})
		return
	}
	if hdr := encodeProxyHeader(at.spec.ProxyProtocol, si.RemoteAddr, local.RemoteAddr()); len(hdr) > 0 {
		if _, err := local.Write(hdr); err != nil {
			_ = local.Close()
			return
		}
	}
	fromPub, toPub := weld(local, st, st)
	at.metrics.bytesIn.Add(fromPub)
	at.metrics.bytesOut.Add(toPub)
}

func isLocalHTTPS(spec TunnelSpec) bool {
	if strings.EqualFold(spec.Proto, "https") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(spec.Addr)), "https://")
}

// forwardHTTP forwards one HTTP exchange to the local service over a pooled,
// keep-alive connection and streams the response straight back to the edge,
// teeing a bounded copy of each body to the request inspector when enabled.
func (a *Agent) forwardHTTP(st tunnel.Stream, at *activeTunnel, si *proto.StreamInit) {
	br := agentBufioReaderPool.Get().(*bufio.Reader)
	br.Reset(st)
	defer func() {
		br.Reset(nil)
		agentBufioReaderPool.Put(br)
	}()

	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	start := time.Now()

	// Websocket/other Upgrade requests can't use the pooled client; weld raw
	// bytes over a dedicated local connection instead.
	if isUpgradeReq(req) {
		a.forwardUpgrade(st, br, at, req)
		return
	}

	inspectOn := a.cfg.Inspector.Enabled
	var (
		reqMethod  string
		reqHost    string
		reqPath    string
		reqHeaders map[string]string
	)
	if inspectOn {
		reqMethod, reqHost = req.Method, req.Host
		reqPath = req.URL.RequestURI()
		reqHeaders = hdrMap(req.Header)
	}

	// Tee the request body (bounded) as the transport reads it, skipping http.NoBody
	// so GET/HEAD requests preserve http.Transport's zero-body fast path.
	reqCap := &capWriter{max: 0}
	if inspectOn {
		reqCap.max = inspect.MaxBodyCapture
	}
	if req.Body != nil && req.Body != http.NoBody {
		req.Body = &teeReadCloser{r: io.TeeReader(req.Body, reqCap), c: req.Body}
	}

	useHTTPS := isLocalHTTPS(at.spec)
	upProto := strings.ToLower(strings.TrimSpace(at.spec.UpstreamProto))
	if upProto == "h2" {
		useHTTPS = true
	}
	localAddr := normalizeLocalAddr(at.spec.Addr)
	outURL := *req.URL
	if useHTTPS {
		outURL.Scheme = "https"
	} else {
		outURL.Scheme = "http"
	}
	outURL.Host = localAddr
	req.URL = &outURL
	req.RequestURI = "" // must be empty for client requests sent via RoundTrip
	req.Close = false
	stripHopHeaders(req.Header)

	var rt http.RoundTripper
	switch upProto {
	case "h2c", "grpc":
		rt = a.localH2CTransport()
	case "h2":
		rt = a.localH2Transport()
	default:
		if useHTTPS {
			rt = a.localTLSTransport()
		} else {
			rt = a.localTransport()
		}
	}
	resp, err := rt.RoundTrip(req.WithContext(a.ctx))
	if err != nil {
		writeHTTPError(st, http.StatusBadGateway, "local service unreachable")
		a.emit(Event{Type: "error", Err: "forward to " + at.spec.Addr + ": " + err.Error()})
		return
	}

	// Stream the response to the edge, teeing a bounded copy for the inspector.
	respCap := &capWriter{max: 0}
	if inspectOn {
		respCap.max = inspect.MaxBodyCapture
	}
	body := resp.Body
	if body != nil && body != http.NoBody {
		resp.Body = &teeReadCloser{r: io.TeeReader(body, respCap), c: body}
	}
	status := resp.StatusCode
	var respHeaders map[string]string
	if inspectOn {
		respHeaders = hdrMap(resp.Header)
	}

	bw := agentBufioWriterPool.Get().(*bufio.Writer)
	bw.Reset(st)
	if isStreamedResponse(resp) {
		resp.Body = &flushBeforeRead{ReadCloser: resp.Body, flush: bw.Flush}
	}
	writeErr := resp.Write(bw)
	if writeErr == nil {
		writeErr = bw.Flush()
	}
	bw.Reset(nil)
	agentBufioWriterPool.Put(bw)
	_ = resp.Body.Close()
	if writeErr != nil {
		return
	}

	at.metrics.requests.Add(1)
	at.metrics.bytesIn.Add(reqCap.total)
	at.metrics.bytesOut.Add(respCap.total)

	if inspectOn {
		captured := a.insp.Add(inspect.CapturedRequest{
			TunnelID:    at.clientTunnelID,
			Proto:       si.Proto,
			Method:      reqMethod,
			Host:        reqHost,
			Path:        reqPath,
			Status:      status,
			StartedAt:   start,
			DurationMs:  time.Since(start).Milliseconds(),
			ReqHeaders:  reqHeaders,
			RespHeaders: respHeaders,
			ReqBody:     reqCap.buf,
			RespBody:    respCap.buf,
			BytesIn:     reqCap.total,
			BytesOut:    respCap.total,
			LocalAddr:   localAddr,
		})
		a.emit(Event{Type: "request", Request: &captured})
	}
}

// forwardHTTPBinary handles binary-framed HTTP streams (Proto="http-bin"):
// reads a single length-prefixed HTTPRequestMeta frame, executes the local
// RoundTrip over the pooled transport, optionally gzip-compresses uncompressed
// text/JS/CSS/JSON responses before crossing the WAN, and streams a single
// HTTPResponseMeta frame + raw body bytes straight back to the edge.
func (a *Agent) forwardHTTPBinary(st tunnel.Stream, at *activeTunnel, si *proto.StreamInit) {
	br := agentBufioReaderPool.Get().(*bufio.Reader)
	br.Reset(st)
	defer func() {
		br.Reset(nil)
		agentBufioReaderPool.Put(br)
	}()

	reqMeta, err := proto.ReadHTTPRequestMeta(br)
	if err != nil {
		return
	}
	start := time.Now()

	parsedURL, err := url.ParseRequestURI(reqMeta.RequestURI)
	if err != nil {
		_ = proto.WriteHTTPResponseMeta(st, &proto.HTTPResponseMeta{
			StatusCode:    http.StatusBadRequest,
			ContentLength: int64(len("bad request\n")),
			Headers:       http.Header{"Content-Type": []string{"text/plain"}},
		})
		_, _ = io.WriteString(st, "bad request\n")
		return
	}

	inspectOn := a.cfg.Inspector.Enabled
	reqMethod := reqMeta.Method
	reqHost := reqMeta.Host
	reqPath := reqMeta.RequestURI
	var reqHeaders map[string]string
	if inspectOn {
		reqHeaders = hdrMap(reqMeta.Headers)
	}

	clientAcceptsGzip := acceptsGzip(reqMeta.Headers)

	var body io.ReadCloser = http.NoBody
	reqCap := &capWriter{max: 0}
	if inspectOn {
		reqCap.max = inspect.MaxBodyCapture
	}
	if reqMeta.ContentLength > 0 {
		body = &teeReadCloser{r: io.TeeReader(io.LimitReader(br, reqMeta.ContentLength), reqCap), c: io.NopCloser(nil)}
	} else if reqMeta.ContentLength < 0 {
		body = &teeReadCloser{r: io.TeeReader(br, reqCap), c: io.NopCloser(nil)}
	}

	useHTTPS := isLocalHTTPS(at.spec)
	upProto := strings.ToLower(strings.TrimSpace(at.spec.UpstreamProto))
	if upProto == "h2" {
		useHTTPS = true
	}
	localAddr := normalizeLocalAddr(at.spec.Addr)
	if useHTTPS {
		parsedURL.Scheme = "https"
	} else {
		parsedURL.Scheme = "http"
	}
	parsedURL.Host = localAddr

	req := (&http.Request{
		Method:        reqMethod,
		URL:           parsedURL,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        reqMeta.Headers,
		Body:          body,
		ContentLength: reqMeta.ContentLength,
		Host:          reqHost,
	}).WithContext(a.ctx)
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	stripHopHeaders(req.Header)

	var rt http.RoundTripper
	switch upProto {
	case "h2c", "grpc":
		rt = a.localH2CTransport()
	case "h2":
		rt = a.localH2Transport()
	default:
		if useHTTPS {
			rt = a.localTLSTransport()
		} else {
			rt = a.localTransport()
		}
	}

	resp, err := rt.RoundTrip(req)
	if err != nil {
		const msg = "local service unreachable\n"
		_ = proto.WriteHTTPResponseMeta(st, &proto.HTTPResponseMeta{
			StatusCode:    http.StatusBadGateway,
			ContentLength: int64(len(msg)),
			Headers:       http.Header{"Content-Type": []string{"text/plain"}},
		})
		_, _ = io.WriteString(st, msg)
		a.emit(Event{Type: "error", Err: "forward to " + at.spec.Addr + ": " + err.Error()})
		return
	}
	defer func() { _ = resp.Body.Close() }()

	status := resp.StatusCode
	hdrs := resp.Header.Clone()
	if hdrs == nil {
		hdrs = make(http.Header)
	}
	stripHopHeaders(hdrs)

	streamed := isStreamedResponse(resp)
	compress := clientAcceptsGzip && shouldCompressResponse(reqMethod, resp)
	respCL := resp.ContentLength
	if compress {
		hdrs.Set("Content-Encoding", "gzip")
		appendVary(hdrs, "Accept-Encoding")
		hdrs.Del("Content-Length")
		hdrs.Del("Accept-Ranges")
		respCL = -1
	}

	var respHeaders map[string]string
	if inspectOn {
		respHeaders = hdrMap(hdrs)
	}

	respCap := &capWriter{max: 0}
	if inspectOn && !shouldSkipInspectorBody(reqPath, hdrs) {
		respCap.max = inspect.MaxBodyCapture
	}
	var srcBody io.Reader = http.NoBody
	if resp.Body != nil && resp.Body != http.NoBody {
		srcBody = io.TeeReader(resp.Body, respCap)
	}

	bw := agentBufioWriterPool.Get().(*bufio.Writer)
	bw.Reset(st)
	defer func() {
		bw.Reset(nil)
		agentBufioWriterPool.Put(bw)
	}()

	if err := proto.WriteHTTPResponseMeta(bw, &proto.HTTPResponseMeta{
		StatusCode:    status,
		ContentLength: respCL,
		Headers:       hdrs,
	}); err != nil {
		return
	}

	noBody := reqMethod == http.MethodHead || status == http.StatusNoContent || status == http.StatusNotModified || (status >= 100 && status < 200)
	var writeErr error
	if !noBody {
		if streamed {
			// The app may pause before (or between) body chunks: send the
			// response head now rather than when the body ends.
			writeErr = bw.Flush()
		}
		if writeErr != nil {
			return
		}
		if compress {
			zw := agentGzipPool.Get().(*gzip.Writer)
			zw.Reset(bw)
			if streamed {
				writeErr = copyFlushing(zw, srcBody, func() error {
					if err := zw.Flush(); err != nil {
						return err
					}
					return bw.Flush()
				})
			} else {
				_, writeErr = copyPooled(zw, srcBody)
			}
			if cerr := zw.Close(); writeErr == nil {
				writeErr = cerr
			}
			zw.Reset(io.Discard)
			agentGzipPool.Put(zw)
		} else if streamed {
			writeErr = copyFlushing(bw, srcBody, bw.Flush)
		} else {
			_, writeErr = copyPooled(bw, srcBody)
		}
	}
	if writeErr == nil {
		writeErr = bw.Flush()
	}
	if writeErr != nil {
		// The app stopped mid-response (or the edge is gone): a clean end would
		// make what was sent look complete.
		tunnel.Abort(st)
		return
	}

	at.metrics.requests.Add(1)
	at.metrics.bytesIn.Add(reqCap.total)
	at.metrics.bytesOut.Add(respCap.total)

	if inspectOn {
		scheme := "http"
		if si.Meta != nil && si.Meta["scheme"] != "" {
			scheme = si.Meta["scheme"]
		}
		captured := a.insp.Add(inspect.CapturedRequest{
			TunnelID:    at.clientTunnelID,
			Proto:       scheme,
			Method:      reqMethod,
			Host:        reqHost,
			Path:        reqPath,
			Status:      status,
			StartedAt:   start,
			DurationMs:  time.Since(start).Milliseconds(),
			ReqHeaders:  reqHeaders,
			RespHeaders: respHeaders,
			ReqBody:     reqCap.buf,
			RespBody:    respCap.buf,
			BytesIn:     reqCap.total,
			BytesOut:    respCap.total,
			LocalAddr:   localAddr,
		})
		a.emit(Event{Type: "request", Request: &captured})
	}
}

func acceptsGzip(h http.Header) bool {
	if h == nil {
		return false
	}
	for _, v := range h.Values("Accept-Encoding") {
		for _, part := range strings.Split(v, ",") {
			enc, _, _ := strings.Cut(part, ";")
			if strings.EqualFold(strings.TrimSpace(enc), "gzip") {
				return true
			}
		}
	}
	return false
}

func shouldCompressResponse(method string, resp *http.Response) bool {
	if resp == nil || method == http.MethodHead {
		return false
	}
	if resp.StatusCode < 200 || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified || resp.StatusCode == http.StatusPartialContent {
		return false
	}
	if resp.Header.Get("Content-Encoding") != "" {
		return false
	}
	if resp.ContentLength >= 0 && resp.ContentLength < 1024 {
		return false
	}
	if isStreamingResponseHeaders(resp.Header) {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if semi := strings.IndexByte(ct, ';'); semi >= 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	if strings.HasPrefix(ct, "text/") {
		return true
	}
	switch ct {
	case "application/javascript",
		"application/x-javascript",
		"application/json",
		"application/xml",
		"application/xhtml+xml",
		"application/rss+xml",
		"application/atom+xml",
		"application/wasm",
		"image/svg+xml":
		return true
	}
	return false
}

func isStreamingResponseHeaders(h http.Header) bool {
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

// isStreamedResponse reports whether a response must be relayed as it arrives.
// A response of unknown length may be generated over time (streamed HTML, AI
// chat output, long polling), so holding it in a 32 KiB buffer would delay its
// first byte until the app finishes.
func isStreamedResponse(resp *http.Response) bool {
	return resp.ContentLength < 0 || isStreamingResponseHeaders(resp.Header)
}

func appendVary(h http.Header, token string) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}

func shouldSkipInspectorBody(reqPath string, h http.Header) bool {
	p := strings.ToLower(reqPath)
	if q := strings.IndexByte(p, '?'); q >= 0 {
		p = p[:q]
	}
	if strings.Contains(p, "/_next/static/") || strings.Contains(p, "/node_modules/") {
		return true
	}
	for _, ext := range []string{".js", ".mjs", ".css", ".map", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".woff", ".woff2", ".ttf", ".wasm", ".mp4", ".webm"} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	ct := strings.ToLower(h.Get("Content-Type"))
	return strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "font/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "application/wasm")
}

// flushBeforeRead pushes out everything written so far before each read that may
// block waiting for the local service.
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

// copyFlushing copies src to dst, calling flush after every chunk. The last
// chunk is left to the caller, which has to close or flush dst anyway.
func copyFlushing(dst io.Writer, src io.Reader, flush func() error) error {
	bp := agentCopyBufPool.Get().(*[]byte)
	defer agentCopyBufPool.Put(bp)
	buf := *bp
	for {
		nr, rerr := src.Read(buf)
		if nr > 0 {
			if _, werr := dst.Write(buf[:nr]); werr != nil {
				return werr
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				return nil
			}
			return rerr
		}
		if nr > 0 {
			if ferr := flush(); ferr != nil {
				return ferr
			}
		}
	}
}

// forwardUpgrade handles websocket/other Upgrade requests by dialing a dedicated
// local connection (TCP or TLS when the local service is HTTPS) and welding raw
// bytes both ways, including any bytes already buffered off the edge stream.
func (a *Agent) forwardUpgrade(st tunnel.Stream, clientRead io.Reader, at *activeTunnel, req *http.Request) {
	addr := normalizeLocalAddr(at.spec.Addr)
	var (
		local net.Conn
		err   error
	)
	if isLocalHTTPS(at.spec) {
		local, err = tls.DialWithDialer(
			&net.Dialer{Timeout: localDialTimeout},
			"tcp",
			addr,
			a.localTLSConfig(),
		)
	} else {
		local, err = net.DialTimeout("tcp", addr, localDialTimeout)
	}
	if err != nil {
		writeHTTPError(st, http.StatusBadGateway, "local service unreachable")
		a.emit(Event{Type: "error", Err: "dial local " + at.spec.Addr + ": " + err.Error()})
		return
	}
	if err := req.Write(local); err != nil {
		_ = local.Close()
		return
	}
	fromPub, toPub := weld(local, st, clientRead)
	at.metrics.bytesIn.Add(fromPub)
	at.metrics.bytesOut.Add(toPub)
}

// forwardUDP translates UDP packets between the edge and a local UDP socket.
// When the session supports RFC 9221 QUIC datagrams and the edge provides a
// dgram_flow ID, MTU-sized datagrams fly directly via SendDatagram/ReceiveDatagram
// with zero head-of-line blocking; jumbo packets and TCP/WS fallback sessions
// use single-write uint16-length-prefixed frames over st.
func (a *Agent) forwardUDP(st tunnel.Stream, at *activeTunnel, si *proto.StreamInit) {
	local, err := net.Dial("udp", normalizeLocalAddr(at.spec.Addr))
	if err != nil {
		a.emit(Event{Type: "error", Err: "dial local udp " + at.spec.Addr + ": " + err.Error()})
		return
	}
	defer func() { _ = local.Close() }()

	var (
		flowID uint64
		ds     tunnel.DatagramSession
	)
	if si != nil && si.Meta != nil {
		if raw := si.Meta["dgram_flow"]; raw != "" {
			if id, perr := strconv.ParseUint(raw, 10, 64); perr == nil && id != 0 {
				a.mu.RLock()
				sess := a.sess
				a.mu.RUnlock()
				if d, ok := sess.(tunnel.DatagramSession); ok {
					flowID = id
					ds = d
					a.registerUDPFlow(flowID, agentUDPFlow{conn: local, at: at})
					defer a.unregisterUDPFlow(flowID)
					// Tell the edge our datagram route is registered so it can
					// switch immediately from stream framing to QUIC datagrams.
					var ready [2]byte
					_, _ = st.Write(ready[:])
				}
			}
		}
	}

	// stream -> local (initial packets, jumbo packets, or TCP/WS fallback)
	go func() {
		var hdr [2]byte
		buf := make([]byte, 65535)
		for {
			if _, err := io.ReadFull(st, hdr[:]); err != nil {
				_ = local.Close()
				return
			}
			n := int(binary.BigEndian.Uint16(hdr[:]))
			if n == 0 {
				continue
			}
			if _, err := io.ReadFull(st, buf[:n]); err != nil {
				_ = local.Close()
				return
			}
			if _, err := local.Write(buf[:n]); err != nil {
				return
			}
			at.metrics.bytesIn.Add(int64(n))
		}
	}()

	// local -> edge (QUIC datagrams fast path, single-write stream fallback)
	buf := make([]byte, 65535)
	for {
		n, err := local.Read(buf)
		if err != nil {
			return
		}
		if ds != nil && flowID != 0 && n+tunnel.DatagramHeaderSize <= ds.MaxDatagramPayloadSize() {
			bp := agentUDPFramePool.Get().(*[]byte)
			frame := tunnel.EncodeUDPDatagram(*bp, flowID, buf[:n])
			derr := ds.SendDatagram(frame)
			if cap(frame) <= 4096 {
				*bp = frame[:0]
				agentUDPFramePool.Put(bp)
			}
			if derr == nil {
				at.metrics.bytesOut.Add(int64(n))
				continue
			}
		}
		if err := writeAgentUDPFrame(st, buf[:n]); err != nil {
			return
		}
		at.metrics.bytesOut.Add(int64(n))
	}
}

func writeAgentUDPFrame(st tunnel.Stream, payload []byte) error {
	need := 2 + len(payload)
	bp := agentUDPFramePool.Get().(*[]byte)
	frame := *bp
	if cap(frame) < need {
		frame = make([]byte, need)
	} else {
		frame = frame[:need]
	}
	binary.BigEndian.PutUint16(frame[:2], uint16(len(payload))) // #nosec G115 -- payload <= 65535
	copy(frame[2:], payload)
	_, err := st.Write(frame)
	if cap(frame) <= 8192 {
		*bp = frame[:0]
		agentUDPFramePool.Put(bp)
	}
	return err
}

func copyPooled(dst io.Writer, src io.Reader) (int64, error) {
	if _, ok := src.(io.WriterTo); ok {
		return io.Copy(dst, src)
	}
	if _, ok := dst.(io.ReaderFrom); ok {
		return io.Copy(dst, src)
	}
	bp := agentCopyBufPool.Get().(*[]byte)
	defer agentCopyBufPool.Put(bp)
	return io.CopyBuffer(dst, src, *bp)
}

type writeCloser interface {
	CloseWrite() error
}

func closeWrite(c net.Conn) bool {
	if wc, ok := c.(writeCloser); ok {
		_ = wc.CloseWrite()
		return true
	}
	_ = c.Close()
	return false
}

// weld copies bytes both ways between a local conn and an edge stream with
// pooled buffers and proper TCP/QUIC half-close propagation. fromEdge is the
// reader for the edge side (the stream itself, or a *bufio.Reader when bytes
// were already buffered off it).
func weld(local net.Conn, st tunnel.Stream, fromEdge io.Reader) (fromPublic, toPublic int64) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		var err error
		toPublic, err = copyPooled(st, local)
		if err != nil {
			_ = st.Close()
			_ = local.Close()
			return
		}
		if !closeWrite(st) {
			_ = local.Close()
		}
	}()

	var fromErr error
	fromPublic, fromErr = copyPooled(local, fromEdge)
	if fromErr != nil {
		_ = local.Close()
		_ = st.Close()
	} else if !closeWrite(local) {
		_ = st.Close()
	}

	<-done
	_ = local.Close()
	_ = st.Close()
	return fromPublic, toPublic
}

// capWriter counts every byte written and retains only the first max of them for
// the inspector, discarding the rest. Used as the sink of an io.TeeReader so a
// bounded copy is captured while the body streams through untouched.
type capWriter struct {
	max   int
	buf   []byte
	total int64
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.total += int64(len(p))
	if room := w.max - len(w.buf); room > 0 {
		if room > len(p) {
			room = len(p)
		}
		w.buf = append(w.buf, p[:room]...)
	}
	return len(p), nil
}

// teeReadCloser reads through r (typically an io.TeeReader) while closing c (the
// original body), so a body can be captured as it streams without buffering.
type teeReadCloser struct {
	r io.Reader
	c io.Closer
}

func (t *teeReadCloser) Read(p []byte) (int, error) { return t.r.Read(p) }
func (t *teeReadCloser) Close() error               { return t.c.Close() }

func writeHTTPError(w io.Writer, status int, msg string) {
	_, _ = fmt.Fprintf(w, "HTTP/1.1 %d %s\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		status, http.StatusText(status), len(msg)+1, msg+"\n")
}

func isUpgradeReq(req *http.Request) bool {
	for _, v := range req.Header.Values("Connection") {
		for _, tok := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(tok), "upgrade") {
				return true
			}
		}
	}
	return false
}

func hdrMap(h http.Header) map[string]string {
	m := make(map[string]string, len(h))
	for k, v := range h {
		m[k] = strings.Join(v, ", ")
	}
	return m
}

func normalizeLocalAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "localhost:80"
	}
	// Strip a scheme if the user passed one.
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	if !strings.Contains(addr, ":") {
		return "localhost:" + addr
	}
	return addr
}
