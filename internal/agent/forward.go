package agent

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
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
			return bufio.NewReaderSize(nil, 4096)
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

	writeErr := resp.Write(st)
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
			&tls.Config{InsecureSkipVerify: true}, // #nosec G402 -- local loopback HTTPS services commonly use self-signed dev certificates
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
