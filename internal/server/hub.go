package server

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

// boundTunnel is a single registered tunnel homed on this edge, tying a route to
// the owning agent session.
type boundTunnel struct {
	clientTunnelID string
	accountID      string
	plan           string
	ttype          proto.TunnelType
	host           string // http/https/tls routing key (empty for tcp/udp)
	port           int    // tcp/udp assigned port (0 for http/https)
	options        map[string]string
	allowCIDRs     []netip.Prefix
	limiter        *tokenBucket
	session        *agentSession

	// History metadata + live traffic counters. publicURL/startedAt are captured at
	// bind; the atomics accumulate alongside the usage aggregator so the close event
	// can report per-tunnel totals. boundTunnel is always used by pointer, so the
	// atomics are never copied.
	publicURL string
	startedAt time.Time
	bytesIn   atomic.Int64
	bytesOut  atomic.Int64
	requests  atomic.Int64
	released  atomic.Bool
	leaseID   string
	limit     int
}

// addTraffic accumulates this tunnel's lifetime byte/request counters.
func (bt *boundTunnel) addTraffic(in, out, req int64) {
	bt.bytesIn.Add(in)
	bt.bytesOut.Add(out)
	bt.requests.Add(req)
}

// agentSession wraps a live tunnel.Session plus the identity resolved at Hello
// time and the set of tunnels the agent has bound.
type agentSession struct {
	sess      tunnel.Session
	control   tunnel.Stream // the control stream (first stream opened by the agent)
	sessionID string
	accountID string
	plan      string
	apiKey    string

	mu      sync.Mutex
	bindMu  sync.Mutex
	closed  bool
	tunnels map[string]*boundTunnel // by clientTunnelID

	writeMu sync.Mutex // serializes writes to the control stream

	// RFC 9221 QUIC datagram routing for UDP tunnels (enabled when the agent
	// advertises "udp-dgram" and sess implements tunnel.DatagramSession).
	dgramSess  tunnel.DatagramSession
	udpFlowSeq atomic.Uint64
	udpFlowsMu sync.RWMutex
	udpFlows   map[uint64]*udpFlow

	// supportsBinaryHTTP is set when the agent advertises proto.FeatureBinaryHTTP
	// ("http-bin"), enabling binary HTTP header framing + raw body streaming.
	supportsBinaryHTTP bool

	// Extra parallel data-only sessions attached by the same agent (HA pool)
	// to provide multiple independent congestion windows per tunnel.
	poolMu  sync.RWMutex
	pool    []tunnel.Session
	poolSeq atomic.Uint64
}

func (a *agentSession) attachPoolSession(s tunnel.Session) {
	a.poolMu.Lock()
	a.pool = append(a.pool, s)
	a.poolMu.Unlock()
}

func (a *agentSession) detachPoolSession(s tunnel.Session) {
	a.poolMu.Lock()
	for i, existing := range a.pool {
		if existing == s {
			a.pool = append(a.pool[:i], a.pool[i+1:]...)
			break
		}
	}
	a.poolMu.Unlock()
}

func (a *agentSession) closePoolSessions() {
	a.poolMu.Lock()
	extra := append([]tunnel.Session(nil), a.pool...)
	a.pool = nil
	a.poolMu.Unlock()
	for _, s := range extra {
		_ = s.CloseWithError(0, "primary session closed")
	}
}

// openDataStreamRaw opens a fresh data stream across the primary session and
// any attached HA pool sessions round-robin, falling back to the primary
// session if a pooled session fails.
func (a *agentSession) openDataStreamRaw(ctx context.Context) (tunnel.Stream, error) {
	a.poolMu.RLock()
	n := len(a.pool)
	var chosen tunnel.Session
	if n > 0 {
		idx := int(a.poolSeq.Add(1) % uint64(n+1)) // #nosec G115 -- bounded by len(a.pool)+1
		if idx == 0 {
			chosen = a.sess
		} else {
			chosen = a.pool[idx-1]
		}
	} else {
		chosen = a.sess
	}
	a.poolMu.RUnlock()

	st, err := chosen.OpenStream(ctx)
	if err != nil && chosen != a.sess {
		st, err = a.sess.OpenStream(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("open data stream: %w", err)
	}
	return st, nil
}

func (a *agentSession) registerUDPFlow(f *udpFlow) uint64 {
	id := a.udpFlowSeq.Add(1)
	a.udpFlowsMu.Lock()
	if a.udpFlows == nil {
		a.udpFlows = make(map[uint64]*udpFlow)
	}
	a.udpFlows[id] = f
	a.udpFlowsMu.Unlock()
	return id
}

func (a *agentSession) unregisterUDPFlow(id uint64) {
	if id == 0 {
		return
	}
	a.udpFlowsMu.Lock()
	delete(a.udpFlows, id)
	a.udpFlowsMu.Unlock()
}

func (a *agentSession) lookupUDPFlow(id uint64) *udpFlow {
	a.udpFlowsMu.RLock()
	f := a.udpFlows[id]
	a.udpFlowsMu.RUnlock()
	return f
}

// controlStream returns the session's control stream (may be nil pre-handshake).
func (a *agentSession) controlStream() tunnel.Stream { return a.control }

// writeControl serializes an envelope write onto the control stream.
func (a *agentSession) writeControl(env *proto.Envelope) error {
	a.writeMu.Lock()
	defer a.writeMu.Unlock()
	return proto.WriteMsg(a.control, env)
}

// openDataStream opens a fresh data stream to the agent and writes the
// StreamInit header, returning the stream ready for welding.
func (a *agentSession) openDataStream(ctx context.Context, init *proto.StreamInit) (tunnel.Stream, error) {
	st, err := a.openDataStreamRaw(ctx)
	if err != nil {
		return nil, err
	}
	if err := proto.WriteStreamInit(st, init); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("write stream init: %w", err)
	}
	return st, nil
}

// Hub is the in-process routing table for tunnels homed on this edge. It is the
// fast path; the shared Registry (Redis) mirrors routes for cross-edge lookup.
type Hub struct {
	mu        sync.RWMutex
	byHost    map[string]*boundTunnel // hostname -> tunnel
	byTCPPort map[int]*boundTunnel    // tcp port -> tunnel
	byUDPPort map[int]*boundTunnel    // udp port -> tunnel
	sessions  map[string]*agentSession
}

// NewHub creates an empty routing hub.
func NewHub() *Hub {
	return &Hub{
		byHost:    make(map[string]*boundTunnel),
		byTCPPort: make(map[int]*boundTunnel),
		byUDPPort: make(map[int]*boundTunnel),
		sessions:  make(map[string]*agentSession),
	}
}

func (h *Hub) portMapLocked(proto string) map[int]*boundTunnel {
	if proto == "udp" {
		return h.byUDPPort
	}
	return h.byTCPPort
}

func (h *Hub) addSession(a *agentSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sessions[a.sessionID] = a
}

func (h *Hub) removeSession(a *agentSession) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, a.sessionID)
	for _, bt := range a.tunnels {
		if bt.host != "" && h.byHost[bt.host] == bt {
			delete(h.byHost, bt.host)
		}
		if bt.port != 0 {
			pm := h.portMapLocked(protoForType(bt.ttype))
			if pm[bt.port] == bt {
				delete(pm, bt.port)
			}
		}
	}
}

// bindHost registers an HTTP/HTTPS/TLS route. Returns an error if the host is
// already taken by another session.
func (h *Hub) bindHost(bt *boundTunnel) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing, ok := h.byHost[bt.host]; ok && existing != bt {
		return fmt.Errorf("host %q already bound", bt.host)
	}
	h.byHost[bt.host] = bt
	return nil
}

// bindPort registers a TCP/UDP route on an assigned port.
func (h *Hub) bindPort(bt *boundTunnel) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	typ := protoForType(bt.ttype)
	pm := h.portMapLocked(typ)
	if existing, ok := pm[bt.port]; ok && existing != bt {
		return fmt.Errorf("port %s:%d already bound", typ, bt.port)
	}
	pm[bt.port] = bt
	return nil
}

func (h *Hub) unbind(bt *boundTunnel) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if bt.host != "" && h.byHost[bt.host] == bt {
		delete(h.byHost, bt.host)
	}
	if bt.port != 0 {
		pm := h.portMapLocked(protoForType(bt.ttype))
		if pm[bt.port] == bt {
			delete(pm, bt.port)
		}
	}
}

// LookupSession returns an active primary agent session by ID, or nil.
func (h *Hub) LookupSession(id string) *agentSession {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessions[id]
}

// LookupHost returns the tunnel bound to a hostname, or nil.
func (h *Hub) LookupHost(host string) *boundTunnel {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.byHost[host]
}

// LookupPort returns the tunnel bound to a proto+port, or nil.
func (h *Hub) LookupPort(proto string, port int) *boundTunnel {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.portMapLocked(proto)[port]
}

// Stats reports current counts for metrics.
func (h *Hub) Stats() (sessions, tunnels int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions), len(h.byHost) + len(h.byTCPPort) + len(h.byUDPPort)
}

// SnapshotRoutes returns the routes homed on this edge (for the registry TTL
// refresher). Host and port tunnels are both included so their shared-registry
// entries don't lapse while the tunnel is still live.
func (h *Hub) SnapshotRoutes() []Route {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Route, 0, len(h.byHost)+len(h.byTCPPort)+len(h.byUDPPort))
	for host := range h.byHost {
		out = append(out, Route{Host: host})
	}
	for port := range h.byTCPPort {
		out = append(out, Route{Proto: "tcp", Port: port})
	}
	for port := range h.byUDPPort {
		out = append(out, Route{Proto: "udp", Port: port})
	}
	return out
}

func (h *Hub) snapshotTunnels() []*boundTunnel {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*boundTunnel, 0, len(h.byHost)+len(h.byTCPPort)+len(h.byUDPPort))
	for _, bt := range h.byHost {
		out = append(out, bt)
	}
	for _, bt := range h.byTCPPort {
		out = append(out, bt)
	}
	for _, bt := range h.byUDPPort {
		out = append(out, bt)
	}
	return out
}

// SnapshotSessions returns a copy of the current sessions (for drain/broadcast).
func (h *Hub) SnapshotSessions() []*agentSession {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*agentSession, 0, len(h.sessions))
	for _, a := range h.sessions {
		out = append(out, a)
	}
	return out
}

func protoForType(t proto.TunnelType) string {
	switch t {
	case proto.TunnelType_UDP:
		return "udp"
	case proto.TunnelType_TCP:
		return "tcp"
	case proto.TunnelType_TLS:
		return "tls"
	case proto.TunnelType_HTTPS:
		return "https"
	default:
		return "http"
	}
}
