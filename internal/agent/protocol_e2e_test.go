package agent_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent"
	"github.com/trqsh-uz/trqsh/internal/server"
)

func startEdgeWithOpts(t *testing.T, mutate func(*server.Config)) *server.Server {
	t.Helper()
	t.Setenv("TRQSH_CLIENT_KIND", agent.ClientKindDesktop)
	cfg := server.DefaultConfig()
	cfg.BaseDomain = "lvh.me"
	cfg.QUICAddr = "127.0.0.1:0"
	cfg.TCPAddr = "127.0.0.1:0"
	cfg.HTTPAddr = "127.0.0.1:0"
	cfg.HTTPSAddr = "127.0.0.1:0"
	cfg.MetricsAddr = "127.0.0.1:0"
	cfg.HeartbeatInterval = 0
	if mutate != nil {
		mutate(&cfg)
	}
	srv, err := server.New(cfg, testLogger())
	if err != nil {
		t.Fatalf("edge new: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Run(ctx) }()
	select {
	case <-srv.Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("edge not ready")
	}
	return srv
}

func TestLocalHTTPSUpstreamSelfSigned(t *testing.T) {
	local := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			http.Error(w, "expected TLS from agent", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, "local-https-ok:"+r.URL.Path)
	}))
	defer local.Close()
	localAddr := strings.TrimPrefix(local.URL, "https://")

	edge := startEdge(t)
	core := newCore(t, edge.AgentAddr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:     "https",
		Addr:      localAddr,
		Subdomain: "localtls",
	})
	if err != nil {
		t.Fatalf("StartTunnel(https): %v", err)
	}

	req, _ := http.NewRequest("GET", "http://"+edge.HTTPAddr().String()+"/secure", nil)
	req.Host = "localtls.lvh.me"
	body := doGET(t, req)
	if body != "local-https-ok:/secure" {
		t.Fatalf("got body %q, want %q", body, "local-https-ok:/secure")
	}
}

func TestTLSPassthroughUserTunnelEndToEnd(t *testing.T) {
	// Spin up a local TLS server with a unique CommonName so we can prove the
	// edge spliced raw TLS straight through without terminating it.
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	const wantCN = "user-backend-passthrough.lvh.me"
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(99),
		Subject:      pkix.Name{CommonName: wantCN},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"mybackend.lvh.me"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_, _ = io.WriteString(c, "hello-from-e2e-tls-backend")
			}(c)
		}
	}()

	edge := startEdge(t)
	core := newCore(t, edge.AgentAddr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:     "tls",
		Addr:      ln.Addr().String(),
		Subdomain: "mybackend",
	})
	if err != nil {
		t.Fatalf("StartTunnel(tls): %v", err)
	}

	// Dial the edge's HTTPS port with matching SNI; we MUST receive the
	// backend's own certificate and raw TLS stream.
	c, err := tls.Dial("tcp", edge.HTTPSAddr().String(), &tls.Config{
		ServerName:         "mybackend.lvh.me",
		InsecureSkipVerify: true,
	})
	if err != nil {
		t.Fatalf("tls.Dial edge: %v", err)
	}
	defer func() { _ = c.Close() }()
	certs := c.ConnectionState().PeerCertificates
	if len(certs) == 0 || certs[0].Subject.CommonName != wantCN {
		gotCN := ""
		if len(certs) > 0 {
			gotCN = certs[0].Subject.CommonName
		}
		t.Fatalf("expected backend cert CN=%q (passthrough), got CN=%q", wantCN, gotCN)
	}
	got, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(got) != "hello-from-e2e-tls-backend" {
		t.Fatalf("got %q, want hello-from-e2e-tls-backend", got)
	}

	// Plain HTTP to a TLS passthrough tunnel must redirect to HTTPS.
	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, _ := http.NewRequest("GET", "http://"+edge.HTTPAddr().String()+"/x", nil)
	req.Host = "mybackend.lvh.me"
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("plain HTTP GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("expected 301 redirect for plain HTTP on TLS tunnel, got %d", resp.StatusCode)
	}
}

func TestTCPHalfClosePreservesResponse(t *testing.T) {
	// Local TCP server reads until client sends FIN (CloseWrite), THEN replies.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				in, err := io.ReadAll(c)
				if err != nil {
					return
				}
				_, _ = c.Write([]byte("echo-after-fin:" + string(in)))
			}(c)
		}
	}()

	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.PortMin = 24000
		cfg.PortMax = 24020
	})
	core := newCore(t, edge.AgentAddr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tn, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto: "tcp",
		Addr:  ln.Addr().String(),
	})
	if err != nil {
		t.Fatalf("StartTunnel(tcp): %v", err)
	}
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(tn.PublicURL, "tcp://"))
	if err != nil {
		t.Fatalf("parse public url %q: %v", tn.PublicURL, err)
	}

	raw, err := net.DialTimeout("tcp", "127.0.0.1:"+portStr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial tcp tunnel: %v", err)
	}
	tc := raw.(*net.TCPConn)
	defer func() { _ = tc.Close() }()

	if _, err := tc.Write([]byte("request-payload")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := tc.CloseWrite(); err != nil {
		t.Fatalf("CloseWrite: %v", err)
	}
	_ = tc.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, err := io.ReadAll(tc)
	if err != nil {
		t.Fatalf("ReadAll after half-close: %v", err)
	}
	if string(resp) != "echo-after-fin:request-payload" {
		t.Fatalf("got %q, want %q", resp, "echo-after-fin:request-payload")
	}
}

func TestUDPQUICDatagramsAndJumboFallback(t *testing.T) {
	local, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatalf("ListenUDP: %v", err)
	}
	defer func() { _ = local.Close() }()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, raddr, err := local.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = local.WriteToUDP(buf[:n], raddr)
		}
	}()

	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.PortMin = 24100
		cfg.PortMax = 24120
	})
	core := newCore(t, edge.AgentAddr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tn, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto: "udp",
		Addr:  local.LocalAddr().String(),
	})
	if err != nil {
		t.Fatalf("StartTunnel(udp): %v", err)
	}
	_, portStr, err := net.SplitHostPort(strings.TrimPrefix(tn.PublicURL, "udp://"))
	if err != nil {
		t.Fatalf("parse public url %q: %v", tn.PublicURL, err)
	}

	client, err := net.Dial("udp", "127.0.0.1:"+portStr)
	if err != nil {
		t.Fatalf("dial udp tunnel: %v", err)
	}
	defer func() { _ = client.Close() }()

	// Send 15 small packets (first opens flow + triggers dgramReady; subsequent
	// fly over RFC 9221 QUIC datagrams).
	buf := make([]byte, 65535)
	for i := 0; i < 15; i++ {
		msg := []byte(fmt.Sprintf("udp-pkt-%02d", i))
		if _, err := client.Write(msg); err != nil {
			t.Fatalf("write pkt %d: %v", i, err)
		}
		_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, err := client.Read(buf)
		if err != nil {
			t.Fatalf("read pkt %d: %v", i, err)
		}
		if !bytes.Equal(buf[:n], msg) {
			t.Fatalf("pkt %d mismatch: got %q want %q", i, buf[:n], msg)
		}
	}

	// Send a jumbo 3000-byte UDP datagram exceeding QUIC datagram MTU to verify
	// seamless stream fallback on the same flow.
	jumbo := bytes.Repeat([]byte("J"), 3000)
	if _, err := client.Write(jumbo); err != nil {
		t.Fatalf("write jumbo: %v", err)
	}
	_ = client.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, err := client.Read(buf)
	if err != nil {
		t.Fatalf("read jumbo: %v", err)
	}
	if !bytes.Equal(buf[:n], jumbo) {
		t.Fatalf("jumbo mismatch: got %d bytes, want %d", n, len(jumbo))
	}
}

func TestSSEStreamingOverHTTP2(t *testing.T) {
	firstReceived := make(chan struct{})
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: chunk-1\n\n")
		flusher.Flush()
		// Block chunk-2 until the public H2 client actually receives chunk-1.
		// If the edge buffered SSE over H2, this would deadlock and time out!
		select {
		case <-firstReceived:
		case <-time.After(4 * time.Second):
			return
		}
		_, _ = io.WriteString(w, "data: chunk-2\n\n")
		flusher.Flush()
	}))
	defer local.Close()
	localAddr := strings.TrimPrefix(local.URL, "http://")

	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.EnableH2 = true
	})
	core := newCore(t, edge.AgentAddr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:     "http",
		Addr:      localAddr,
		Subdomain: "sseh2",
	})
	if err != nil {
		t.Fatalf("StartTunnel: %v", err)
	}

	var protos http.Protocols
	protos.SetHTTP2(true)
	tr := &http.Transport{
		Protocols: &protos,
		TLSClientConfig: &tls.Config{
			ServerName:         "sseh2.lvh.me",
			InsecureSkipVerify: true,
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 8 * time.Second}

	req, _ := http.NewRequest("GET", "https://"+edge.HTTPSAddr().String()+"/events", nil)
	req.Host = "sseh2.lvh.me"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("H2 SSE GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ProtoMajor != 2 {
		t.Fatalf("expected HTTP/2, got %s", resp.Proto)
	}

	sc := bufio.NewScanner(resp.Body)
	gotFirst := false
	for sc.Scan() {
		line := sc.Text()
		if line == "data: chunk-1" {
			gotFirst = true
			close(firstReceived)
			break
		}
	}
	if !gotFirst {
		t.Fatalf("did not receive chunk-1 before stream closed (SSE buffered over H2)")
	}
	gotSecond := false
	for sc.Scan() {
		if sc.Text() == "data: chunk-2" {
			gotSecond = true
			break
		}
	}
	if !gotSecond {
		t.Fatalf("did not receive chunk-2")
	}
}

func TestInspectorDisabledSkipsCapture(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "fast-path-ok")
	}))
	defer local.Close()
	localAddr := strings.TrimPrefix(local.URL, "http://")

	edge := startEdge(t)
	cfg := agent.DefaultConfig()
	cfg.Server = edge.AgentAddr().String()
	cfg.Insecure = true
	cfg.Transport = "quic"
	cfg.APIKey = "tq_test"
	cfg.Inspector.Enabled = false
	core := agent.New(cfg, testLogger())
	t.Cleanup(func() { _ = core.Shutdown(context.Background()) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:     "http",
		Addr:      localAddr,
		Subdomain: "noinsp",
	})
	if err != nil {
		t.Fatalf("StartTunnel: %v", err)
	}

	req, _ := http.NewRequest("GET", "http://"+edge.HTTPAddr().String()+"/ping", nil)
	req.Host = "noinsp.lvh.me"
	if body := doGET(t, req); body != "fast-path-ok" {
		t.Fatalf("got %q, want fast-path-ok", body)
	}
	if got := len(core.Inspector().List()); got != 0 {
		t.Fatalf("expected 0 captured requests when inspector is disabled, got %d", got)
	}
}

func TestPerTunnelAllowCIDRsAndPublicHost(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "allowed-ok")
	}))
	defer local.Close()
	localAddr := strings.TrimPrefix(local.URL, "http://")

	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.PublicHost = "us.edge.lvh.me"
		cfg.PortMin = 24200
		cfg.PortMax = 24220
	})
	core := newCore(t, edge.AgentAddr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Tunnel allowing only 203.0.113.0/24 must reject loopback 127.0.0.1 with 403.
	_, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:      "http",
		Addr:       localAddr,
		Subdomain:  "locked",
		AllowCIDRs: "203.0.113.0/24",
	})
	if err != nil {
		t.Fatalf("StartTunnel(locked): %v", err)
	}
	req, _ := http.NewRequest("GET", "http://"+edge.HTTPAddr().String()+"/", nil)
	req.Host = "locked.lvh.me"
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("GET locked: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed IP, got %d", resp.StatusCode)
	}

	// Tunnel allowing 127.0.0.0/8 must succeed.
	_, err = core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:      "http",
		Addr:       localAddr,
		Subdomain:  "openloop",
		AllowCIDRs: "127.0.0.0/8, ::1",
	})
	if err != nil {
		t.Fatalf("StartTunnel(openloop): %v", err)
	}
	req2, _ := http.NewRequest("GET", "http://"+edge.HTTPAddr().String()+"/", nil)
	req2.Host = "openloop.lvh.me"
	if body := doGET(t, req2); body != "allowed-ok" {
		t.Fatalf("got %q, want allowed-ok", body)
	}

	// TCP tunnel must advertise TRQSH_PUBLIC_HOST in its PublicURL.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	tcpTn, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto: "tcp",
		Addr:  ln.Addr().String(),
	})
	if err != nil {
		t.Fatalf("StartTunnel(tcp): %v", err)
	}
	if !strings.HasPrefix(tcpTn.PublicURL, "tcp://us.edge.lvh.me:") {
		t.Fatalf("expected PublicHost in TCP URL, got %q", tcpTn.PublicURL)
	}
}

func TestTCPProxyProtocolV2Header(t *testing.T) {
	gotHeader := make(chan []byte, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		// PROXY v2 IPv4 header is 16 + 12 = 28 bytes, followed by payload.
		buf := make([]byte, 28+5)
		_, _ = io.ReadFull(c, buf)
		gotHeader <- buf
	}()

	edge := startEdgeWithOpts(t, func(cfg *server.Config) {
		cfg.PortMin = 24250
		cfg.PortMax = 24270
	})
	core := newCore(t, edge.AgentAddr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tn, err := core.StartTunnel(ctx, agent.TunnelSpec{
		Proto:         "tcp",
		Addr:          ln.Addr().String(),
		ProxyProtocol: "v2",
	})
	if err != nil {
		t.Fatalf("StartTunnel(tcp proxy v2): %v", err)
	}
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(tn.PublicURL, "tcp://"))
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+portStr, 5*time.Second)
	if err != nil {
		t.Fatalf("dial tcp tunnel: %v", err)
	}
	_, _ = c.Write([]byte("hello"))
	_ = c.Close()

	select {
	case buf := <-gotHeader:
		wantSig := []byte{0x0D, 0x0A, 0x0D, 0x0A, 0x00, 0x0D, 0x0A, 0x51, 0x55, 0x49, 0x54, 0x0A}
		if !bytes.Equal(buf[:12], wantSig) {
			t.Fatalf("bad PROXY v2 signature: %x", buf[:12])
		}
		if buf[12] != 0x21 || buf[13] != 0x11 {
			t.Fatalf("bad PROXY v2 ver/fam: %x %x", buf[12], buf[13])
		}
		if string(buf[28:]) != "hello" {
			t.Fatalf("payload after PROXY v2 header = %q, want hello", buf[28:])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for PROXY v2 header")
	}
}
