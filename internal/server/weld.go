package server

import (
	"fmt"
	"html"
	"io"
	"net"
	"sync"
)

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32<<10)
		return &b
	},
}

// copyPooled copies from src to dst using a pooled 32 KiB buffer, skipping the
// buffer when src implements io.WriterTo or dst implements io.ReaderFrom so
// kernel splice(2) / zero-copy fast paths avoid userspace buffer overhead.
func copyPooled(dst io.Writer, src io.Reader) (int64, error) {
	if _, ok := src.(io.WriterTo); ok {
		return io.Copy(dst, src)
	}
	if _, ok := dst.(io.ReaderFrom); ok {
		return io.Copy(dst, src)
	}
	bp := copyBufPool.Get().(*[]byte)
	defer copyBufPool.Put(bp)
	return io.CopyBuffer(dst, src, *bp)
}

type writeCloser interface {
	CloseWrite() error
}

// closeWrite propagates a TCP/QUIC half-close FIN when supported, falling back
// to Close() only if the conn cannot half-close.
func closeWrite(c net.Conn) bool {
	if wc, ok := c.(writeCloser); ok {
		_ = wc.CloseWrite()
		return true
	}
	_ = c.Close()
	return false
}

// meteredReader reports bytes as they are read. Usage is counted while a transfer
// runs, not when it ends: a connection can stay open for days, and an edge that
// restarts must not forget what has already passed through it.
type meteredReader struct {
	r   io.Reader
	add func(int64)
}

func (m meteredReader) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	if n > 0 {
		m.add(int64(n))
	}
	return n, err
}

// metered wraps r so add sees every chunk; a nil add leaves r untouched.
func metered(r io.Reader, add func(int64)) io.Reader {
	if add == nil {
		return r
	}
	return meteredReader{r: r, add: add}
}

// rawJoin welds a public connection to a downstream conn (an agent data stream, or
// a peer edge's forwarding conn — both are net.Conn), copying bytes in both
// directions with proper half-close propagation and pooled copy buffers.
// clientRead is the reader for the public side (a *bufio.Reader when bytes were
// already buffered, else the conn). It returns bytes sent downstream (up) and
// received from downstream (down). count, when set, is told about each chunk as
// it passes; pass nil for traffic that is not billed here.
func rawJoin(clientConn net.Conn, clientRead io.Reader, agent net.Conn, count func(up, down int64)) (up, down int64) {
	var countUp, countDown func(int64)
	if count != nil {
		countUp = func(n int64) { count(n, 0) }
		countDown = func(n int64) { count(0, n) }
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var err error
		down, err = copyPooled(clientConn, metered(agent, countDown)) // agent -> public
		if err != nil {
			_ = clientConn.Close()
			_ = agent.Close()
			return
		}
		if !closeWrite(clientConn) {
			_ = agent.Close()
		}
	}()

	var upErr error
	up, upErr = copyPooled(agent, metered(clientRead, countUp)) // public -> agent
	if upErr != nil {
		_ = agent.Close()
		_ = clientConn.Close()
	} else if !closeWrite(agent) {
		_ = clientConn.Close()
	}

	<-done
	_ = agent.Close()
	_ = clientConn.Close()
	return up, down
}

// branded404 is the response body for an unknown host — a small, on-brand page.
// host is HTML-escaped: it comes straight from the client's Host header, so
// reflecting it raw would be an XSS sink (low-severity, since browsers set Host
// themselves, but escaped regardless as defense in depth).
func branded404(host string) string {
	return fmt.Sprintf(`<!doctype html>
<html><head><meta charset="utf-8"><title>Tunnel offline · trqsh</title>
<style>body{font-family:ui-sans-serif,system-ui,sans-serif;background:#0b0d12;color:#e6e8ee;
display:grid;place-items:center;height:100vh;margin:0}main{max-width:32rem;text-align:center;padding:2rem}
h1{font-size:1.5rem;margin:0 0 .5rem}code{background:#181b22;padding:.15rem .4rem;border-radius:.35rem}
p{color:#9aa3b2;line-height:1.5}a{color:#7aa2ff}</style></head>
<body><main><h1>This tunnel is offline</h1>
<p>No active tunnel is serving <code>%s</code>. If this is your tunnel, make sure the
trqsh agent is running and connected.</p>
<p><a href="https://trqsh.uz">trqsh.uz</a></p></main></body></html>`, html.EscapeString(host))
}

// writeHTTPResponse writes a minimal HTTP/1.1 response with a body to a raw conn.
func writeHTTPResponse(conn net.Conn, status int, reason, contentType, body string) {
	_, _ = fmt.Fprintf(conn, "HTTP/1.1 %d %s\r\n", status, reason)
	_, _ = fmt.Fprintf(conn, "Content-Type: %s\r\n", contentType)
	_, _ = fmt.Fprintf(conn, "Content-Length: %d\r\n", len(body))
	_, _ = fmt.Fprintf(conn, "Connection: close\r\n\r\n")
	_, _ = io.WriteString(conn, body)
}
