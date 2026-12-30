package agent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

// Client kinds sent in Hello.client_kind (plan/00 §1, plan/13 Phase 3).
const (
	ClientKindDesktop = "desktop"
	ClientKindCLI     = "cli"
)

// ClientKind resolves this process's client kind: TRQSH_CLIENT_KIND when set
// (the desktop app sets it to "desktop" when spawning its bundled agent),
// otherwise "cli" (hand-run daemon/console from a source build). This is a
// policy signal for the edge, not a security boundary — anyone who can set
// the env var can claim either kind.
func ClientKind() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("TRQSH_CLIENT_KIND"))); v != "" {
		return v
	}
	return ClientKindCLI
}

var errEdgeDraining = errors.New("edge draining")

// sanitizeLog escapes newlines/carriage-returns in a value before it's
// written to a log line, so a user-chosen tunnel name (or anything else
// crossing a trust boundary) can't forge fake log entries.
var logEscaper = strings.NewReplacer("\n", "\\n", "\r", "\\r")

func sanitizeLog(s string) string { return logEscaper.Replace(s) }

// ensureConnected dials and authenticates if not already connected.
func (a *Agent) ensureConnected(ctx context.Context) error {
	a.mu.Lock()
	connected := a.connected
	a.mu.Unlock()
	if connected {
		return nil
	}
	return a.connect(ctx)
}

// connect dials the edge, opens the control stream, and authenticates.
func (a *Agent) connect(ctx context.Context) error {
	a.connectMu.Lock()
	defer a.connectMu.Unlock()
	a.mu.Lock()
	if a.closed || a.loggedOut {
		a.mu.Unlock()
		return &Error{Code: proto.CodeAuthRequired, Message: "sign in before starting a tunnel"}
	}
	if a.connected {
		a.mu.Unlock()
		return nil
	}
	cfg, identityGen := a.cfg, a.identityGen
	a.mu.Unlock()

	serverAddr := resolveEdgeServer(ctx, cfg)
	sess, err := a.dialer.Dial(ctx, serverAddr)
	if err != nil && serverAddr != cfg.Server {
		// Fall back to the configured default endpoint if the regional PoP is unreachable.
		a.log.Warn("regional edge dial failed; falling back to default", "regional", serverAddr, "fallback", cfg.Server, "err", err)
		serverAddr = cfg.Server
		sess, err = a.dialer.Dial(ctx, serverAddr)
	}
	if err != nil {
		return &Error{Code: proto.CodeUpstreamUnreachable, Message: "cannot reach edge: " + err.Error()}
	}
	control, err := sess.OpenStream(ctx)
	if err != nil {
		_ = sess.CloseWithError(0, "no control stream")
		return &Error{Code: proto.CodeInternal, Message: err.Error()}
	}

	apiKey := cfg.APIKey
	if apiKey == "" {
		apiKey = "tq_dev_local" // #nosec G101 -- dev fallback constant, not a real credential; a real edge requires a valid key
	}
	hello := &proto.Hello{
		ProtocolVersion: "1",
		AgentVersion:    Version,
		Os:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		ApiKey:          apiKey,
		RegionHint:      cfg.Region,
		Features:        []string{"quic", "tcp", "udp", "udp-dgram", proto.FeatureBinaryHTTP},
		ClientKind:      ClientKind(),
	}
	if err := proto.WriteMsg(control, &proto.Envelope{Msg: &proto.Envelope_Hello{Hello: hello}}); err != nil {
		_ = sess.CloseWithError(0, "hello failed")
		return &Error{Code: proto.CodeInternal, Message: err.Error()}
	}
	_ = control.SetReadDeadline(time.Now().Add(15 * time.Second))
	env, err := proto.ReadMsg(control)
	_ = control.SetReadDeadline(time.Time{})
	if err != nil {
		_ = sess.CloseWithError(0, "no auth resp")
		return &Error{Code: proto.CodeInternal, Message: err.Error()}
	}
	ar := env.GetAuthResp()
	if ar == nil {
		_ = sess.CloseWithError(0, "bad auth resp")
		return &Error{Code: proto.CodeInternal, Message: "expected AuthResp"}
	}
	if !ar.Ok {
		_ = sess.CloseWithError(0, "auth denied")
		return errorFromResp(ar.Error)
	}

	a.mu.Lock()
	if a.closed || a.loggedOut || a.identityGen != identityGen {
		a.mu.Unlock()
		_ = sess.CloseWithError(0, "identity changed during connection")
		return &Error{Code: proto.CodeAuthRequired, Message: "identity changed during connection"}
	}
	if prevCancel := a.poolCancel; prevCancel != nil {
		prevCancel()
	}
	poolCtx, poolCancel := context.WithCancel(a.ctx)
	a.sess = sess
	a.control = control
	a.poolCancel = poolCancel
	a.connected = true
	a.accountID = ar.AccountId
	a.plan = ar.Plan
	a.kind = string(sess.Kind())
	a.activeEdge = serverAddr
	gen := a.sessGen.Add(1)
	a.mu.Unlock()

	a.log.Info("connected to edge", "edge", serverAddr, "kind", sess.Kind(), "plan", ar.Plan)
	st := a.Status()
	a.emit(Event{Type: "status", Status: &st})

	go a.controlLoop(control, gen)
	go a.acceptLoop(sess, gen)
	if ds, ok := sess.(tunnel.DatagramSession); ok {
		go a.datagramLoop(ds, gen)
	}
	// Spawn extra parallel HA data-only sessions attached to this primary
	// session so concurrent HTTP streams spread across multiple independent
	// QUIC congestion windows (default 3 total = 1 primary + 2 pooled).
	haTotal := cfg.HAConnections
	if haTotal <= 0 {
		haTotal = 3
	}
	if haTotal > 4 {
		haTotal = 4
	}
	if ar.SessionId != "" && haTotal > 1 {
		for i := 1; i < haTotal; i++ {
			go a.maintainPoolSession(poolCtx, serverAddr, apiKey, cfg.Region, ar.SessionId, gen, i)
		}
	}
	return nil
}

// maintainPoolSession keeps one extra parallel data-only session attached to
// the active primary session. If this pooled session drops, it reconnects
// silently without disturbing the primary session or any bound tunnels.
func (a *Agent) maintainPoolSession(ctx context.Context, serverAddr, apiKey, region, primarySessionID string, gen uint64, idx int) {
	// Stagger slightly so the primary session + initial tunnel bind take priority.
	stagger := time.NewTimer(time.Duration(idx) * 150 * time.Millisecond)
	select {
	case <-stagger.C:
	case <-ctx.Done():
		stagger.Stop()
		return
	}
	stagger.Stop()

	for {
		if ctx.Err() != nil || gen != a.sessGen.Load() {
			return
		}
		sess, err := a.dialer.Dial(ctx, serverAddr)
		if err != nil {
			if !sleepContext(ctx, 2*time.Second) {
				return
			}
			continue
		}
		control, err := sess.OpenStream(ctx)
		if err != nil {
			_ = sess.CloseWithError(0, "pool no control stream")
			if !sleepContext(ctx, 2*time.Second) {
				return
			}
			continue
		}
		hello := &proto.Hello{
			ProtocolVersion: "1",
			AgentVersion:    Version,
			Os:              runtime.GOOS,
			Arch:            runtime.GOARCH,
			ApiKey:          apiKey,
			RegionHint:      region,
			Features:        []string{"pool:" + primarySessionID, proto.FeatureBinaryHTTP},
			ClientKind:      ClientKind(),
		}
		if err := proto.WriteMsg(control, &proto.Envelope{Msg: &proto.Envelope_Hello{Hello: hello}}); err != nil {
			_ = sess.CloseWithError(0, "pool hello failed")
			if !sleepContext(ctx, 2*time.Second) {
				return
			}
			continue
		}
		_ = control.SetReadDeadline(time.Now().Add(10 * time.Second))
		env, err := proto.ReadMsg(control)
		_ = control.SetReadDeadline(time.Time{})
		if err != nil || env.GetAuthResp() == nil || !env.GetAuthResp().Ok {
			_ = sess.CloseWithError(0, "pool auth rejected")
			// Older edges that don't support pool:<id> reject cleanly; back off
			// rather than tight-looping.
			if !sleepContext(ctx, 30*time.Second) {
				return
			}
			continue
		}

		// Close this pool session as soon as the primary generation ends.
		done := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				_ = sess.CloseWithError(0, "primary ended")
			case <-done:
			}
		}()

		// Serve incoming data streams on this pooled session until it closes.
		for {
			st, err := sess.AcceptStream(ctx)
			if err != nil {
				break
			}
			if gen != a.sessGen.Load() {
				_ = st.Close()
				break
			}
			go a.handleDataStream(st)
		}
		close(done)
		_ = sess.CloseWithError(0, "pool closed")

		if !sleepContext(ctx, 2*time.Second) {
			return
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (a *Agent) controlLoop(control tunnel.Stream, gen uint64) {
	for {
		env, err := proto.ReadMsg(control)
		if err != nil {
			a.handleSessionDown(gen, err)
			return
		}
		if gen != a.sessGen.Load() {
			return
		}
		switch env.GetMsg().(type) {
		case *proto.Envelope_BindResp:
			a.deliverBind(env.GetBindResp())
		case *proto.Envelope_Ping:
			_ = a.writeControlForGeneration(&proto.Envelope{Msg: &proto.Envelope_Pong{Pong: &proto.Pong{
				TsUnixMs: env.GetPing().TsUnixMs,
			}}}, gen)
		case *proto.Envelope_Pong:
			// liveness ack
		case *proto.Envelope_Shutdown:
			a.log.Warn("edge draining", "reason", env.GetShutdown().Reason)
			a.emit(Event{Type: "error", Err: "edge draining; reconnecting"})
			a.handleSessionDown(gen, errEdgeDraining)
			return
		case *proto.Envelope_Error:
			a.emit(Event{Type: "error", Err: env.GetError().Message})
		}
	}
}

func (a *Agent) acceptLoop(sess tunnel.Session, gen uint64) {
	for {
		st, err := sess.AcceptStream(a.ctx)
		if err != nil {
			a.handleSessionDown(gen, err)
			return
		}
		if gen != a.sessGen.Load() {
			_ = st.Close()
			return
		}
		go a.handleDataStream(st)
	}
}

// datagramLoop receives RFC 9221 QUIC datagrams from the edge and writes them
// directly into the matching local UDP socket without stream framing or HOL blocking.
func (a *Agent) datagramLoop(ds tunnel.DatagramSession, gen uint64) {
	for {
		frame, err := ds.ReceiveDatagram(a.ctx)
		if err != nil {
			return
		}
		if gen != a.sessGen.Load() {
			return
		}
		flowID, payload, err := tunnel.DecodeUDPDatagram(frame)
		if err != nil {
			continue
		}
		a.udpFlowsMu.RLock()
		f, ok := a.udpFlows[flowID]
		a.udpFlowsMu.RUnlock()
		if !ok {
			continue
		}
		if _, err := f.conn.Write(payload); err == nil {
			f.at.metrics.bytesIn.Add(int64(len(payload)))
		}
	}
}

// bind sends a BindTunnel and waits for the matching BindResp.
func (a *Agent) bind(ctx context.Context, spec TunnelSpec, identityGen ...uint64) (Tunnel, error) {
	a.mu.Lock()
	if len(identityGen) > 0 && identityGen[0] != a.identityGen {
		a.mu.Unlock()
		return Tunnel{}, &Error{Code: proto.CodeAuthRequired, Message: "identity changed during bind"}
	}
	gen := a.sessGen.Load()
	a.mu.Unlock()
	clientTunnelID := "ct_" + randHex(6)
	ttype, _ := tunnelType(spec.Proto)

	options := map[string]string{}
	if spec.BasicAuth != "" {
		options["basic_auth"] = spec.BasicAuth
	}
	if spec.HostHeader != "" {
		options["host_header"] = spec.HostHeader
	}
	if spec.AllowCIDRs != "" {
		options["allow_cidrs"] = spec.AllowCIDRs
	}
	if spec.ProxyProtocol != "" {
		options["proxy_protocol"] = spec.ProxyProtocol
	}
	if spec.UpstreamProto != "" {
		options["upstream_proto"] = spec.UpstreamProto
	}

	ch := make(chan *proto.BindResp, 1)
	a.pendMu.Lock()
	a.pendingBinds[clientTunnelID] = ch
	a.pendMu.Unlock()
	defer func() {
		a.pendMu.Lock()
		delete(a.pendingBinds, clientTunnelID)
		a.pendMu.Unlock()
	}()

	bind := &proto.BindTunnel{
		ClientTunnelId: clientTunnelID,
		Type:           ttype,
		Subdomain:      spec.Subdomain,
		CustomDomain:   spec.CustomDomain,
		RemotePort:     uint32(spec.RemotePort), // #nosec G115 -- a real TCP/UDP port (0-65535)
		Options:        options,
	}
	if err := a.writeControlForGeneration(&proto.Envelope{Msg: &proto.Envelope_Bind{Bind: bind}}, gen); err != nil {
		return Tunnel{}, err
	}

	select {
	case br := <-ch:
		if !br.Ok {
			return Tunnel{}, errorFromResp(br.Error)
		}
		at := &activeTunnel{
			spec:           spec,
			clientTunnelID: clientTunnelID,
			publicURL:      br.PublicUrl,
			assignedHost:   br.AssignedHost,
			assignedPort:   int(br.AssignedPort),
			status:         "online",
			createdAt:      time.Now(),
		}
		a.mu.Lock()
		if gen != a.sessGen.Load() || !a.connected {
			a.mu.Unlock()
			return Tunnel{}, &Error{Code: proto.CodeAuthRequired, Message: "session changed during bind"}
		}
		a.tunnels[clientTunnelID] = at
		view := at.view()
		a.mu.Unlock()
		a.log.Info("tunnel online", "name", sanitizeLog(spec.Name), "url", sanitizeLog(br.PublicUrl))
		a.emit(Event{Type: "tunnel", Tunnel: &view})
		return view, nil
	case <-time.After(20 * time.Second):
		return Tunnel{}, &Error{Code: proto.CodeInternal, Message: "bind timed out"}
	case <-ctx.Done():
		return Tunnel{}, ctx.Err()
	}
}

func (a *Agent) deliverBind(br *proto.BindResp) {
	if br == nil {
		return
	}
	a.pendMu.Lock()
	ch := a.pendingBinds[br.ClientTunnelId]
	a.pendMu.Unlock()
	if ch != nil {
		select {
		case ch <- br:
		default:
		}
	}
}

// activeTunnel lookup by client tunnel id.
func (a *Agent) lookupTunnel(id string) *activeTunnel {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.tunnels[id]
}

func randHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

var (
	geoHTTPClient     = &http.Client{Timeout: 2 * time.Second}
	rttProbeTimeout   = 800 * time.Millisecond
	probeEndpointFunc = tcpProbeEndpoint
)

type geoRegion struct {
	Code     string `json:"code"`
	Endpoint string `json:"endpoint"`
}

type geoResp struct {
	Region  geoRegion   `json:"region"`
	Regions []geoRegion `json:"regions"`
}

// tcpProbeEndpoint tests TCP reachability/RTT to an edge endpoint and closes
// the socket immediately upon handshake completion.
func tcpProbeEndpoint(ctx context.Context, addr string) error {
	d := net.Dialer{Timeout: rttProbeTimeout}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	_ = c.Close()
	return nil
}

// selectFastestEndpoint races parallel TCP probes across candidate regional
// edge endpoints and returns the first one to complete its handshake,
// canceling the remaining probes immediately. Returns "" if none succeed.
func selectFastestEndpoint(ctx context.Context, endpoints []string) string {
	seen := make(map[string]struct{}, len(endpoints))
	unique := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		ep = strings.TrimSpace(ep)
		if ep == "" {
			continue
		}
		if _, dup := seen[ep]; dup {
			continue
		}
		seen[ep] = struct{}{}
		unique = append(unique, ep)
	}
	if len(unique) == 0 {
		return ""
	}
	if len(unique) == 1 {
		return unique[0]
	}

	pctx, cancel := context.WithTimeout(ctx, rttProbeTimeout)
	defer cancel()

	winner := make(chan string, len(unique))
	var wg sync.WaitGroup
	probe := probeEndpointFunc
	for _, ep := range unique {
		wg.Add(1)
		go func(addr string) {
			defer wg.Done()
			if err := probe(pctx, addr); err == nil {
				select {
				case winner <- addr:
					cancel()
				default:
				}
			}
		}(ep)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case ep := <-winner:
		return ep
	case <-done:
		select {
		case ep := <-winner:
			return ep
		default:
			return ""
		}
	case <-pctx.Done():
		select {
		case ep := <-winner:
			return ep
		default:
			return ""
		}
	}
}

// resolveEdgeServer selects the regional edge endpoint via /v1/geo when the
// agent is using the hosted DefaultServer. In "auto" mode it races TCP probes
// across all published regional endpoints to pick the genuinely lowest-latency
// healthy PoP, falling back to /v1/geo's suggested region and then cfg.Server.
// Explicit custom servers (including local dev and test edges) are dialed
// verbatim without any external lookup.
func resolveEdgeServer(ctx context.Context, cfg Config) string {
	if cfg.Server != DefaultServer {
		return cfg.Server
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.APIBase), "/")
	if base == "" {
		return cfg.Server
	}
	gctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// #nosec G704 -- base is our own configured APIBase (default https://api.trqsh.uz), never untrusted request input
	req, err := http.NewRequestWithContext(gctx, http.MethodGet, base+"/v1/geo", nil)
	if err != nil {
		return cfg.Server
	}
	resp, err := geoHTTPClient.Do(req) // #nosec G704 -- fixed /v1/geo endpoint on configured APIBase
	if err != nil {
		return cfg.Server
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return cfg.Server
	}
	var g geoResp
	if err := json.NewDecoder(resp.Body).Decode(&g); err != nil {
		return cfg.Server
	}
	want := strings.ToLower(strings.TrimSpace(cfg.Region))
	if want == "" || want == "auto" {
		candidates := make([]string, 0, len(g.Regions))
		for _, r := range g.Regions {
			if ep := strings.TrimSpace(r.Endpoint); ep != "" {
				candidates = append(candidates, ep)
			}
		}
		if fastest := selectFastestEndpoint(ctx, candidates); fastest != "" {
			return fastest
		}
		if ep := strings.TrimSpace(g.Region.Endpoint); ep != "" {
			return ep
		}
		return cfg.Server
	}
	for _, r := range g.Regions {
		if strings.EqualFold(r.Code, want) && strings.TrimSpace(r.Endpoint) != "" {
			return strings.TrimSpace(r.Endpoint)
		}
	}
	return cfg.Server
}
