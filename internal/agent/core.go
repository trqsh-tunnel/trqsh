package agent

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trqsh-uz/trqsh/internal/agent/inspect"
	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

// ---- Frozen agent-core API (consumed by the CLI and the GUI, Part 04) ----

// Status is a snapshot of the agent's connection to the edge.
type Status struct {
	Connected bool   `json:"connected"`
	AccountID string `json:"account_id"`
	Plan      string `json:"plan"`
	Edge      string `json:"edge"`
	Kind      string `json:"kind"` // "quic" | "tcp"
}

// TunnelSpec describes a tunnel to open.
type TunnelSpec struct {
	Name          string `json:"name"`
	Proto         string `json:"proto"` // http|https|tls|tcp|udp
	Addr          string `json:"addr"`  // local target, e.g. "localhost:3000"
	Subdomain     string `json:"subdomain,omitempty"`
	CustomDomain  string `json:"custom_domain,omitempty"`
	BasicAuth     string `json:"basic_auth,omitempty"`
	HostHeader    string `json:"host_header,omitempty"`
	AllowCIDRs    string `json:"allow_cidrs,omitempty"`    // optional comma-separated IPs/CIDRs
	ProxyProtocol string `json:"proxy_protocol,omitempty"` // optional "v1" or "v2" for TCP/TLS
	UpstreamProto string `json:"upstream_proto,omitempty"` // optional "h2c" or "h2" for local gRPC/HTTP2
	RemotePort    int    `json:"remote_port,omitempty"`
}

// TunnelMetrics is a snapshot of a tunnel's traffic counters.
type TunnelMetrics struct {
	Connections int64 `json:"connections"`
	Requests    int64 `json:"requests"`
	BytesIn     int64 `json:"bytes_in"`
	BytesOut    int64 `json:"bytes_out"`
}

// Tunnel is an active tunnel's public state.
type Tunnel struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Proto     string        `json:"proto"`
	LocalAddr string        `json:"local_addr"`
	PublicURL string        `json:"public_url"`
	Status    string        `json:"status"` // connecting|online|error
	Metrics   TunnelMetrics `json:"metrics"`
	CreatedAt time.Time     `json:"created_at"` // when the tunnel came online (server-side truth for uptime)
}

// Event is a state change, captured request, or error emitted on Events().
type Event struct {
	Type    string                   `json:"type"` // status|tunnel|request|error|remote
	Status  *Status                  `json:"status,omitempty"`
	Tunnel  *Tunnel                  `json:"tunnel,omitempty"`
	Request *inspect.CapturedRequest `json:"request,omitempty"`
	Err     string                   `json:"err,omitempty"`
	Remote  *RemoteEvent             `json:"remote,omitempty"`
}

// RemoteEvent carries a /qr pairing-relay notification (see remoteapi.go)
// into an Event of Type "remote", so the TUI learns about it through the
// same Events() stream it already consumes for everything else. Kind is
// "command" (a slash command typed on the paired phone — Command holds the
// text), "presence" (the phone connected/disconnected — Connected holds
// which), or "ended" (the pairing session is over).
type RemoteEvent struct {
	Kind      string `json:"kind"`
	Command   string `json:"command,omitempty"`
	Connected bool   `json:"connected,omitempty"`
}

// Core is the interface the CLI and GUI drive. Frozen for Part 04.
type Core interface {
	Login(ctx context.Context, token string) error
	Status() Status
	StartTunnel(ctx context.Context, spec TunnelSpec) (Tunnel, error)
	StopTunnel(ctx context.Context, id string) error
	List() []Tunnel
	Events() <-chan Event
	Shutdown(ctx context.Context) error
}

// ---- Implementation ----

type tunnelMetrics struct {
	connections atomic.Int64
	requests    atomic.Int64
	bytesIn     atomic.Int64
	bytesOut    atomic.Int64
}

func (m *tunnelMetrics) snapshot() TunnelMetrics {
	return TunnelMetrics{
		Connections: m.connections.Load(),
		Requests:    m.requests.Load(),
		BytesIn:     m.bytesIn.Load(),
		BytesOut:    m.bytesOut.Load(),
	}
}

type activeTunnel struct {
	spec           TunnelSpec
	clientTunnelID string
	publicURL      string
	assignedHost   string
	assignedPort   int
	status         string
	rebinding      bool
	createdAt      time.Time
	metrics        tunnelMetrics
}

func (t *activeTunnel) view() Tunnel {
	return Tunnel{
		ID:        t.clientTunnelID,
		Name:      t.spec.Name,
		Proto:     t.spec.Proto,
		LocalAddr: t.spec.Addr,
		PublicURL: t.publicURL,
		Status:    t.status,
		Metrics:   t.metrics.snapshot(),
		CreatedAt: t.createdAt,
	}
}

// agentUDPFlow maps an RFC 9221 QUIC datagram flowID to the local UDP socket
// dialed by forwardUDP so incoming datagrams bypass stream framing.
type agentUDPFlow struct {
	conn net.Conn
	at   *activeTunnel
}

// Agent is the concrete Core implementation.
type Agent struct {
	cfg    Config
	log    *slog.Logger
	dialer *tunnel.Dialer
	insp   *inspect.Recorder

	localRT      http.RoundTripper // pooled keep-alive transport to local HTTP services
	localOnce    sync.Once
	localH2CRT   http.RoundTripper // pooled HTTP/2 cleartext (h2c / gRPC) transport
	localH2COnce sync.Once
	localTLSMu   sync.Mutex
	localTLSRT   http.RoundTripper // pooled keep-alive transport to local HTTPS services
	localH2RT    http.RoundTripper // pooled HTTP/2 over TLS (h2 / gRPC-TLS) transport

	mu          sync.RWMutex
	connectMu   sync.Mutex
	identityMu  sync.Mutex
	identityGen uint64
	loggedOut   bool
	sess        tunnel.Session
	control     tunnel.Stream
	writeMu     sync.Mutex
	connected   bool
	accountID   string
	plan        string
	kind        string
	activeEdge  string
	poolCancel  context.CancelFunc
	tunnels     map[string]*activeTunnel

	udpFlowsMu sync.RWMutex
	udpFlows   map[uint64]agentUDPFlow

	pendMu       sync.Mutex
	pendingBinds map[string]chan *proto.BindResp

	events chan Event

	ctx     context.Context
	cancel  context.CancelFunc
	closed  bool
	sessGen atomic.Uint64
}

var _ Core = (*Agent)(nil)

// New creates an Agent from cfg. It does not connect until StartTunnel.
func New(cfg Config, log *slog.Logger) *Agent {
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{
		cfg:          cfg,
		log:          log,
		insp:         inspect.NewRecorder(256),
		tunnels:      make(map[string]*activeTunnel),
		udpFlows:     make(map[uint64]agentUDPFlow),
		pendingBinds: make(map[string]chan *proto.BindResp),
		events:       make(chan Event, 256),
		ctx:          ctx,
		cancel:       cancel,
	}
	a.dialer = &tunnel.Dialer{
		TLSConfig:   a.clientTLS(),
		DialTimeout: 10 * time.Second,
		KeepAlive:   15 * time.Second,
	}
	switch cfg.forcedTransport() {
	case "quic":
		a.dialer.ForceKind = tunnel.KindQUIC
	case "tcp":
		a.dialer.ForceKind = tunnel.KindTCP
	case "websocket":
		a.dialer.ForceKind = tunnel.KindWebSocket
	}
	return a
}

// Inspector exposes the recorder so the CLI/GUI can serve the inspector UI.
func (a *Agent) Inspector() *inspect.Recorder { return a.insp }

// localTransport returns the pooled HTTP transport used to forward requests to
// local services. Connections are kept alive and reused across requests instead
// of dialing localhost afresh for every request — the main win for pages that
// fire dozens of resource requests, and it avoids churning ephemeral sockets on
// Windows. Built lazily so an agent that only serves TCP/UDP never allocates it.
func (a *Agent) localTransport() http.RoundTripper {
	a.localOnce.Do(func() {
		a.localRT = &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   localDialTimeout,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     false, // speak HTTP/1.1 to local services
			MaxIdleConns:          512,
			MaxIdleConnsPerHost:   128,
			IdleConnTimeout:       90 * time.Second,
			ReadBufferSize:        32 << 10,
			WriteBufferSize:       32 << 10,
			DisableCompression:    true, // pass the upstream's encoding through untouched
			ExpectContinueTimeout: time.Second,
		}
	})
	return a.localRT
}

// localTLSConfig builds the TLS config for local HTTPS / H2 / WSS upstreams.
// Certificate verification is enabled by default and can be relaxed explicitly
// for self-signed dev servers via TRQSH_LOCAL_TLS_INSECURE or TRQSH_INSECURE.
func (a *Agent) localTLSConfig(nextProtos ...string) *tls.Config {
	a.mu.RLock()
	skipVerify := a.cfg.Insecure || a.cfg.LocalTLSInsecure
	a.mu.RUnlock()
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: skipVerify, // #nosec G402 -- explicit dev opt-in via TRQSH_LOCAL_TLS_INSECURE / TRQSH_INSECURE
		NextProtos:         nextProtos,
	}
}

// localTLSTransport returns a pooled keep-alive transport for local HTTPS
// upstreams (e.g. https://localhost:8443).
func (a *Agent) localTLSTransport() http.RoundTripper {
	a.localTLSMu.Lock()
	defer a.localTLSMu.Unlock()
	if a.localTLSRT == nil {
		a.localTLSRT = &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   localDialTimeout,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSClientConfig:       a.localTLSConfig(),
			ForceAttemptHTTP2:     false,
			MaxIdleConns:          512,
			MaxIdleConnsPerHost:   128,
			IdleConnTimeout:       90 * time.Second,
			ReadBufferSize:        32 << 10,
			WriteBufferSize:       32 << 10,
			DisableCompression:    true,
			ExpectContinueTimeout: time.Second,
		}
	}
	return a.localTLSRT
}

// localH2CTransport returns a pooled HTTP/2 cleartext (h2c) transport for
// local gRPC and HTTP/2 services without TLS.
func (a *Agent) localH2CTransport() http.RoundTripper {
	a.localH2COnce.Do(func() {
		var protos http.Protocols
		protos.SetUnencryptedHTTP2(true)
		a.localH2CRT = &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   localDialTimeout,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			Protocols:             &protos,
			MaxIdleConns:          512,
			MaxIdleConnsPerHost:   128,
			IdleConnTimeout:       90 * time.Second,
			ReadBufferSize:        32 << 10,
			WriteBufferSize:       32 << 10,
			DisableCompression:    true,
			ExpectContinueTimeout: time.Second,
		}
	})
	return a.localH2CRT
}

// localH2Transport returns a pooled HTTP/2-over-TLS transport for local TLS
// gRPC and HTTP/2 services.
func (a *Agent) localH2Transport() http.RoundTripper {
	a.localTLSMu.Lock()
	defer a.localTLSMu.Unlock()
	if a.localH2RT == nil {
		var protos http.Protocols
		protos.SetHTTP2(true)
		a.localH2RT = &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   localDialTimeout,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			Protocols:             &protos,
			TLSClientConfig:       a.localTLSConfig("h2"),
			MaxIdleConns:          512,
			MaxIdleConnsPerHost:   128,
			IdleConnTimeout:       90 * time.Second,
			ReadBufferSize:        32 << 10,
			WriteBufferSize:       32 << 10,
			DisableCompression:    true,
			ExpectContinueTimeout: time.Second,
		}
	}
	return a.localH2RT
}

func (a *Agent) clientTLS() *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: a.cfg.Insecure, // #nosec G402 -- dev opt-in via TRQSH_INSECURE, off by default
		NextProtos:         []string{tunnel.ALPNProto},
		ClientSessionCache: tls.NewLRUClientSessionCache(64),
	}
}

func (a *Agent) registerUDPFlow(id uint64, f agentUDPFlow) {
	a.udpFlowsMu.Lock()
	a.udpFlows[id] = f
	a.udpFlowsMu.Unlock()
}

func (a *Agent) unregisterUDPFlow(id uint64) {
	a.udpFlowsMu.Lock()
	delete(a.udpFlows, id)
	a.udpFlowsMu.Unlock()
}

func (a *Agent) clearUDPFlows() {
	a.udpFlowsMu.Lock()
	for id, f := range a.udpFlows {
		_ = f.conn.Close()
		delete(a.udpFlows, id)
	}
	a.udpFlowsMu.Unlock()
}

// Login stores an API key (in memory and persisted to the config file).
func (a *Agent) Login(_ context.Context, token string) error {
	a.identityMu.Lock()
	defer a.identityMu.Unlock()
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()
	cfg.APIKey = token
	if err := cfg.Save(DefaultConfigPath()); err != nil {
		return err
	}
	a.resetIdentity(token, false)
	return nil
}

// Logout keeps the daemon alive while invalidating all in-flight work and the
// edge authentication. Starting another tunnel requires a fresh Login.
func (a *Agent) Logout(_ context.Context) error {
	a.identityMu.Lock()
	defer a.identityMu.Unlock()
	a.resetIdentity("", true)
	return clearStoredAPIKey()
}

func (a *Agent) resetIdentity(token string, loggedOut bool) {
	a.mu.Lock()
	a.identityGen++
	a.sessGen.Add(1)
	sess := a.sess
	poolCancel := a.poolCancel
	a.sess, a.control, a.poolCancel = nil, nil, nil
	a.connected = false
	a.accountID, a.plan, a.kind, a.activeEdge = "", "", "", ""
	a.cfg.APIKey = token
	a.loggedOut = loggedOut
	a.tunnels = make(map[string]*activeTunnel)
	a.mu.Unlock()
	if poolCancel != nil {
		poolCancel()
	}
	a.clearUDPFlows()
	if sess != nil {
		_ = sess.CloseWithError(0, "identity changed")
	}
	st := a.Status()
	a.emit(Event{Type: "status", Status: &st})
}

// Status returns the current connection snapshot.
func (a *Agent) Status() Status {
	a.mu.RLock()
	defer a.mu.RUnlock()
	edge := a.activeEdge
	if edge == "" {
		edge = a.cfg.Server
	}
	return Status{
		Connected: a.connected,
		AccountID: a.accountID,
		Plan:      a.plan,
		Edge:      edge,
		Kind:      a.kind,
	}
}

// RuntimeConfig is the mutable subset of agent configuration exposed to the
// Desktop Settings screen (region preference and local HTTPS TLS verification).
type RuntimeConfig struct {
	Region           string `json:"region"`
	LocalTLSInsecure bool   `json:"local_tls_insecure"`
}

// RuntimeConfig returns the current mutable runtime settings.
func (a *Agent) RuntimeConfig() RuntimeConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	r := strings.TrimSpace(a.cfg.Region)
	if r == "" {
		r = "auto"
	}
	return RuntimeConfig{
		Region:           r,
		LocalTLSInsecure: a.cfg.LocalTLSInsecure,
	}
}

// UpdateRuntimeConfig updates region / local_tls_insecure in memory and on
// disk. Changing Region resets the active edge session (if connected) so the
// reconnect loop immediately re-dials the newly chosen PoP and rebinds tunnels.
func (a *Agent) UpdateRuntimeConfig(rc RuntimeConfig) error {
	region := strings.ToLower(strings.TrimSpace(rc.Region))
	if region == "" {
		region = "auto"
	}
	a.mu.Lock()
	regionChanged := !strings.EqualFold(a.cfg.Region, region)
	tlsChanged := a.cfg.LocalTLSInsecure != rc.LocalTLSInsecure
	a.cfg.Region = region
	a.cfg.LocalTLSInsecure = rc.LocalTLSInsecure
	cfgCopy := a.cfg
	sess := a.sess
	a.mu.Unlock()

	if tlsChanged {
		a.localTLSMu.Lock()
		a.localTLSRT = nil
		a.localH2RT = nil
		a.localTLSMu.Unlock()
	}

	if err := cfgCopy.Save(DefaultConfigPath()); err != nil {
		return err
	}
	if regionChanged && sess != nil {
		_ = sess.CloseWithError(0, "region changed")
	}
	return nil
}

// List returns snapshots of all active tunnels.
func (a *Agent) List() []Tunnel {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]Tunnel, 0, len(a.tunnels))
	for _, t := range a.tunnels {
		out = append(out, t.view())
	}
	return out
}

// Events returns the event stream (state changes, requests, errors).
func (a *Agent) Events() <-chan Event { return a.events }

// StartTunnel connects if needed, binds the tunnel, and returns its public URL.
func (a *Agent) StartTunnel(ctx context.Context, spec TunnelSpec) (Tunnel, error) {
	a.mu.Lock()
	identityGen := a.identityGen
	a.mu.Unlock()
	if spec.Proto == "" {
		spec.Proto = "http"
	}
	if spec.Name == "" {
		spec.Name = spec.Proto + "-" + strings.TrimPrefix(spec.Addr, "localhost:")
	}
	if _, ok := tunnelType(spec.Proto); !ok {
		return Tunnel{}, &Error{Code: proto.CodeProtoUnsupported, Message: "unknown proto " + spec.Proto}
	}
	if err := a.ensureConnected(ctx); err != nil {
		return Tunnel{}, err
	}
	a.mu.Lock()
	changed := a.identityGen != identityGen
	a.mu.Unlock()
	if changed {
		return Tunnel{}, &Error{Code: proto.CodeAuthRequired, Message: "identity changed while starting tunnel"}
	}
	return a.bind(ctx, spec, identityGen)
}

// StopTunnel unbinds a tunnel by id.
func (a *Agent) StopTunnel(ctx context.Context, id string) error {
	a.mu.Lock()
	t := a.tunnels[id]
	control := a.control
	gen := a.sessGen.Load()
	var view Tunnel
	if t != nil {
		view = t.view()
	}
	a.mu.Unlock()
	if t == nil {
		return &Error{Code: proto.CodeInternal, Message: "no such tunnel " + id}
	}
	if control != nil {
		_ = a.writeControlForGeneration(&proto.Envelope{Msg: &proto.Envelope_Unbind{Unbind: &proto.Unbind{
			ClientTunnelId: id,
		}}}, gen)
	}
	a.mu.Lock()
	if a.tunnels[id] == t {
		delete(a.tunnels, id)
	}
	a.mu.Unlock()
	a.emit(Event{Type: "tunnel", Tunnel: &view})
	return nil
}

// Shutdown closes all tunnels and the session.
func (a *Agent) Shutdown(_ context.Context) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	sess := a.sess
	poolCancel := a.poolCancel
	a.poolCancel = nil
	a.mu.Unlock()

	if poolCancel != nil {
		poolCancel()
	}
	a.cancel()
	if sess != nil {
		_ = sess.CloseWithError(0, "agent shutdown")
	}
	return nil
}

// emit delivers an event without blocking (drops if the buffer is full).
func (a *Agent) emit(ev Event) {
	select {
	case a.events <- ev:
	default:
	}
}

func (a *Agent) writeControlForGeneration(env *proto.Envelope, gen uint64) error {
	a.mu.Lock()
	if gen != 0 && gen != a.sessGen.Load() {
		a.mu.Unlock()
		return &Error{Code: proto.CodeAuthRequired, Message: "session changed"}
	}
	control := a.control
	a.mu.Unlock()
	if control == nil {
		return &Error{Code: proto.CodeInternal, Message: "not connected"}
	}
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	return proto.WriteMsg(control, env)
}

func tunnelType(p string) (proto.TunnelType, bool) {
	switch strings.ToLower(p) {
	case "http":
		return proto.TunnelType_HTTP, true
	case "https":
		return proto.TunnelType_HTTPS, true
	case "tls":
		return proto.TunnelType_TLS, true
	case "tcp":
		return proto.TunnelType_TCP, true
	case "udp":
		return proto.TunnelType_UDP, true
	}
	return proto.TunnelType_HTTP, false
}
