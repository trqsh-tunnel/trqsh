package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

// countingProxy forwards TCP to target and counts the connections made.
type countingProxy struct {
	addr  string
	conns atomic.Int64
}

func newCountingProxy(t *testing.T, target func() string) *countingProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &countingProxy{addr: ln.Addr().String()}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			p.conns.Add(1)
			go func() {
				up, err := net.Dial("tcp", target())
				if err != nil {
					_ = c.Close()
					return
				}
				rawJoin(c, c, up, nil)
			}()
		}
	}()
	return p
}

func startMeshEdge(t *testing.T, id, redisURL, advertise string) (*Server, func()) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.BaseDomain, cfg.EdgeID, cfg.RedisURL, cfg.InternalToken = "lvh.me", id, redisURL, "mesh-token"
	cfg.ForwardAddr, cfg.ForwardAdvertiseAddr = "127.0.0.1:0", advertise
	cfg.QUICAddr, cfg.TCPAddr = "127.0.0.1:0", "127.0.0.1:0"
	cfg.HTTPAddr, cfg.HTTPSAddr, cfg.MetricsAddr = "127.0.0.1:0", "127.0.0.1:0", ""
	cfg.EnableH2, cfg.HeartbeatInterval, cfg.DrainTimeout = true, 0, 2*time.Second
	s, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Run(ctx); close(done) }()
	stop := func() { cancel(); <-done }
	t.Cleanup(stop)
	select {
	case <-s.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("edge not ready")
	}
	return s, stop
}

// bindApp connects an agent to edge and serves its data streams with app.
func bindApp(t *testing.T, edge *Server, sub string, opts map[string]string, app func(w io.Writer, r *http.Request)) {
	t.Helper()
	d := &tunnel.Dialer{TLSConfig: &tls.Config{InsecureSkipVerify: true}, ForceKind: tunnel.KindQUIC}
	sess, err := d.Dial(context.Background(), edge.AgentAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.CloseWithError(0, "done") })
	ctrl, err := sess.OpenStream(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = proto.WriteMsg(ctrl, &proto.Envelope{Msg: &proto.Envelope_Hello{Hello: &proto.Hello{ProtocolVersion: "1", ApiKey: "tq_test"}}})
	if _, err := proto.ReadMsg(ctrl); err != nil {
		t.Fatal(err)
	}
	_ = proto.WriteMsg(ctrl, &proto.Envelope{Msg: &proto.Envelope_Bind{Bind: &proto.BindTunnel{
		ClientTunnelId: sub, Type: proto.TunnelType_HTTP, Subdomain: sub, Options: opts,
	}}})
	env, err := proto.ReadMsg(ctrl)
	if err != nil || !env.GetBindResp().GetOk() {
		t.Fatalf("bind: %v %v", env, err)
	}
	go func() {
		for {
			st, err := sess.AcceptStream(context.Background())
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = st.Close() }()
				if _, err := proto.ReadStreamInit(st); err != nil {
					return
				}
				if r, err := http.ReadRequest(bufio.NewReader(st)); err == nil {
					app(st, r)
				}
			}()
		}
	}()
}

func reply(w io.Writer, body string) {
	_, _ = fmt.Fprintf(w, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
}

// describe echoes what the app can see of the visitor.
func describe(w io.Writer, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	reply(w, fmt.Sprintf("%s %s xff=%s proto=%s leak=%q%q ua=%q len=%d", r.Method, r.RequestURI,
		r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Forwarded-Proto"),
		r.Header.Get(forwardAddrHeader), r.Header.Get(forwardSchemeHeader), r.Header.Get("User-Agent"), len(b)))
}

// visitor returns a client for edge's HTTPS ingress, connecting from source.
func visitor(t *testing.T, edge *Server, source string, h2, keepAlive bool) *http.Client {
	t.Helper()
	var protos http.Protocols
	protos.SetHTTP1(!h2)
	protos.SetHTTP2(h2)
	tr := &http.Transport{
		Protocols: &protos, DisableCompression: true, DisableKeepAlives: !keepAlive,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}}
			return d.DialContext(ctx, "tcp", edge.HTTPSAddr().String())
		},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 8 * time.Second}
}

func fetch(t *testing.T, c *http.Client, req *http.Request) (int, string) {
	t.Helper()
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func get(url string) *http.Request {
	r, _ := http.NewRequest("GET", url, nil)
	return r
}

type mesh struct {
	owner, entry *Server
	proxy        *countingProxy
	stopOwner    func()
	redisURL     string
}

// newMesh starts two edges; owner's forwarding address goes through the proxy.
func newMesh(t *testing.T) *mesh {
	t.Helper()
	mr := miniredis.RunT(t)
	m := &mesh{redisURL: "redis://" + mr.Addr()}
	var target atomic.Value
	m.proxy = newCountingProxy(t, func() string { return target.Load().(string) })
	m.owner, m.stopOwner = startMeshEdge(t, "owner", m.redisURL, m.proxy.addr)
	target.Store(m.owner.forwardLn.Addr().String())
	m.entry, _ = startMeshEdge(t, "entry", m.redisURL, "")
	return m
}

// TestForwardPoolReusesConnection: requests from different visitors, over new
// HTTP/1.1 and HTTP/2 connections, share one inter-edge connection, and each
// still carries its own visitor's address.
func TestForwardPoolReusesConnection(t *testing.T) {
	m := newMesh(t)
	bindApp(t, m.owner, "demo", nil, describe)

	for i := range 12 {
		source := fmt.Sprintf("127.0.0.%d", 1+i%3)
		c := visitor(t, m.entry, source, i%2 == 0, false)
		req := get(fmt.Sprintf("https://demo.lvh.me/p%d?q=1", i))
		req.Header.Set("X-Forwarded-For", "6.6.6.6")
		req.Header.Set(forwardAddrHeader, "6.6.6.6:1")
		req.Header.Set(forwardSchemeHeader, "http")
		req.Header.Set("User-Agent", "visitor/1")
		code, body := fetch(t, c, req)
		want := fmt.Sprintf(`GET /p%d?q=1 xff=%s proto=https leak="""" ua="visitor/1" len=0`, i, source)
		if code != 200 || body != want {
			t.Fatalf("request %d: %d %q, want %q", i, code, body, want)
		}
	}
	if n := m.proxy.conns.Load(); n != 1 {
		t.Fatalf("12 requests opened %d inter-edge connections, want 1", n)
	}
}

func TestForwardPoolBodiesAndKeepAlive(t *testing.T) {
	m := newMesh(t)
	bindApp(t, m.owner, "demo", nil, describe)
	big := bytes.Repeat([]byte("x"), 6<<20) // larger than any single flow-control window

	for _, h2 := range []bool{false, true} {
		c := visitor(t, m.entry, "127.0.0.1", h2, true)
		for i := range 3 {
			sized, _ := http.NewRequest("POST", "https://demo.lvh.me/up", bytes.NewReader(big))
			if code, body := fetch(t, c, sized); code != 200 || !strings.HasSuffix(body, fmt.Sprintf("len=%d", len(big))) {
				t.Fatalf("h2=%v sized upload %d: %d %q", h2, i, code, body)
			}
			chunked, _ := http.NewRequest("POST", "https://demo.lvh.me/up", io.MultiReader(strings.NewReader("abc"), strings.NewReader("de")))
			if code, body := fetch(t, c, chunked); code != 200 || !strings.HasSuffix(body, "len=5") {
				t.Fatalf("h2=%v chunked upload %d: %d %q", h2, i, code, body)
			}
			head, _ := http.NewRequest("HEAD", "https://demo.lvh.me/h", nil)
			if code, body := fetch(t, c, head); code != 200 || body != "" {
				t.Fatalf("h2=%v HEAD: %d %q", h2, code, body)
			}
		}
	}
}

// TestForwardPoolEarlyAnswer: the owner answers without reading the upload. The
// visitor gets the answer and the edge does not hang or reuse the connection.
func TestForwardPoolEarlyAnswer(t *testing.T) {
	m := newMesh(t)
	bindApp(t, m.owner, "locked", map[string]string{"basic_auth": "u:p"}, describe)

	conn, err := net.Dial("tcp", m.entry.HTTPAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	// Promise a body but never send it.
	_, _ = io.WriteString(conn, "POST / HTTP/1.1\r\nHost: locked.lvh.me\r\nContent-Length: 100000\r\n\r\npartial")
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 401 || resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatalf("status %d, headers %v", resp.StatusCode, resp.Header)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	if _, err := br.ReadByte(); err == nil {
		t.Fatal("connection was reused with an unread body")
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("connection was left open with an unread body")
	}

	// The same over HTTP/2: the upload stays open until the test ends.
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	go func() { _, _ = io.WriteString(pw, "partial") }()
	stalled, _ := http.NewRequest("POST", "https://locked.lvh.me/", pr)
	if code, _ := fetch(t, visitor(t, m.entry, "127.0.0.1", true, true), stalled); code != 401 {
		t.Fatalf("stalled h2 upload: %d", code)
	}

	req := get("https://locked.lvh.me/ok")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("u:p")))
	if code, _ := fetch(t, visitor(t, m.entry, "127.0.0.1", true, false), req); code != 200 {
		t.Fatalf("with credentials: %d", code)
	}
}

// TestForwardPoolEnforcesVisitorAddress: the IP allowlist is applied per request,
// not per pooled connection.
func TestForwardPoolEnforcesVisitorAddress(t *testing.T) {
	m := newMesh(t)
	bindApp(t, m.owner, "private", map[string]string{"allow_cidrs": "127.0.0.2/32"}, describe)
	for i := range 6 {
		source, want := "127.0.0.2", 200
		if i%2 == 1 {
			source, want = "127.0.0.1", 403
		}
		if code, _ := fetch(t, visitor(t, m.entry, source, i < 3, false), get("https://private.lvh.me/")); code != want {
			t.Fatalf("request %d from %s: %d, want %d", i, source, code, want)
		}
	}
}

func TestForwardPoolStreams(t *testing.T) {
	m := newMesh(t)
	gotFirst := make(chan struct{}, 1)
	bindApp(t, m.owner, "sse", nil, func(w io.Writer, _ *http.Request) {
		_, _ = io.WriteString(w, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nTransfer-Encoding: chunked\r\n\r\n3\r\none\r\n")
		select {
		case <-gotFirst:
			_, _ = io.WriteString(w, "3\r\ntwo\r\n0\r\n\r\n")
		case <-time.After(3 * time.Second):
		}
	})
	for _, h2 := range []bool{false, true} {
		resp, err := visitor(t, m.entry, "127.0.0.1", h2, false).Do(get("https://sse.lvh.me/"))
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 3)
		if _, err := io.ReadFull(resp.Body, buf); err != nil {
			t.Fatalf("h2=%v: first chunk held back: %v", h2, err)
		}
		gotFirst <- struct{}{}
		rest, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil || string(buf)+string(rest) != "onetwo" {
			t.Fatalf("h2=%v: %q%q, %v", h2, buf, rest, err)
		}
	}
}

// TestForwardPoolConcurrent sends more simultaneous requests than one connection
// allows; the pool must grow rather than fail or block.
func TestForwardPoolConcurrent(t *testing.T) {
	m := newMesh(t)
	release := make(chan struct{})
	var waiting atomic.Int64
	const n = forwardPoolStreams + 30
	bindApp(t, m.owner, "busy", nil, func(w io.Writer, _ *http.Request) {
		if waiting.Add(1) == n {
			close(release)
		}
		select {
		case <-release:
			reply(w, "ok")
		case <-time.After(6 * time.Second):
		}
	})
	c := visitor(t, m.entry, "127.0.0.1", true, true)
	var wg sync.WaitGroup
	var failed atomic.Int64
	for range n {
		wg.Go(func() {
			resp, err := c.Do(get("https://busy.lvh.me/"))
			if err != nil {
				failed.Add(1)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			if b, _ := io.ReadAll(resp.Body); string(b) != "ok" {
				failed.Add(1)
			}
		})
	}
	wg.Wait()
	if failed.Load() != 0 {
		t.Fatalf("%d of %d concurrent requests failed (%d reached the app)", failed.Load(), n, waiting.Load())
	}
}

// TestForwardPoolSurvivesOwnerRestart: a dropped pooled connection is replaced.
func TestForwardPoolSurvivesOwnerRestart(t *testing.T) {
	m := newMesh(t)
	bindApp(t, m.owner, "demo", nil, describe)
	c := visitor(t, m.entry, "127.0.0.1", true, false)
	if code, _ := fetch(t, c, get("https://demo.lvh.me/")); code != 200 {
		t.Fatalf("before restart: %d", code)
	}
	m.stopOwner()

	next, _ := startMeshEdge(t, "owner-2", m.redisURL, "")
	bindApp(t, next, "demo", nil, describe)
	var code int
	for range 40 {
		if code, _ = fetch(t, c, get("https://demo.lvh.me/")); code == 200 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("still %d after the owner was replaced", code)
}

// TestForwardOlderPeer: during a rolling deploy either side may run a release
// that only knows dedicated connections.
func TestForwardOlderPeer(t *testing.T) {
	t.Run("older owner", func(t *testing.T) {
		mr := miniredis.RunT(t)
		owner, _ := startMeshEdge(t, "owner", "redis://"+mr.Addr(), "")
		bindApp(t, owner, "demo", nil, describe)
		// Stand in for the older listener: same certificate, no ALPN.
		conf, err := generateForwardServerTLSConfig("mesh-token")
		if err != nil {
			t.Fatal(err)
		}
		ln, err := tls.Listen("tcp", "127.0.0.1:0", conf)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go owner.serveForward(c)
			}
		}()
		if err := owner.reg.RegisterEdge(context.Background(), "owner", ln.Addr().String(), 0); err != nil {
			t.Fatal(err)
		}
		entry, _ := startMeshEdge(t, "entry", "redis://"+mr.Addr(), "")
		for _, h2 := range []bool{true, false, true} {
			req, _ := http.NewRequest("POST", "https://demo.lvh.me/old", strings.NewReader("hello"))
			code, body := fetch(t, visitor(t, entry, "127.0.0.3", h2, false), req)
			if code != 200 || !strings.Contains(body, "xff=127.0.0.3") || !strings.HasSuffix(body, "len=5") {
				t.Fatalf("h2=%v: %d %q", h2, code, body)
			}
		}
	})

	t.Run("older entry", func(t *testing.T) {
		m := newMesh(t)
		bindApp(t, m.owner, "demo", nil, describe)
		conn, err := m.entry.fwd.Dial(context.Background(), "owner", Route{Host: "demo.lvh.me"}, "https", "127.0.0.9:1234")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_, _ = io.WriteString(conn, "GET /old HTTP/1.1\r\nHost: demo.lvh.me\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(resp.Body); !strings.Contains(string(b), "xff=127.0.0.9") {
			t.Fatalf("%q", b)
		}
	})
}

// TestForwardPoolRejectsWrongToken: a peer without the shared token cannot open
// a pooled connection.
func TestForwardPoolRejectsWrongToken(t *testing.T) {
	m := newMesh(t)
	f := m.entry.fwd.(*dialForwarder)
	conf := f.clientTLS.Clone()
	conf.NextProtos = []string{forwardPoolALPN}
	conn, err := f.connect(context.Background(), m.proxy.addr, conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	bad := &dialForwarder{token: "wrong", timeout: time.Second}
	if err := bad.writeHeader(conn, forwardProtoPool, ""); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if n, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatalf("edge answered an unauthenticated peer (%d bytes)", n)
	} else if ne, ok := err.(net.Error); ok && ne.Timeout() {
		t.Fatal("edge kept an unauthenticated connection open")
	}
}
