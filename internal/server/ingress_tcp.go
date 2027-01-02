package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/trqsh-uz/trqsh/pkg/proto"
)

var errPortUnavailable = errors.New("server: no ports available")

// portManager owns the public TCP/UDP port pool and the active listeners.
// A rotating cursor makes free-port allocation O(1) amortized even across
// large 40,000-port ranges.
type portManager struct {
	min, max int

	mu      sync.Mutex
	nextTCP int
	nextUDP int
	usedTCP map[int]bool
	usedUDP map[int]bool
	tcp     map[int]net.Listener
	udp     map[int]*net.UDPConn
}

func newPortManager(min, max int) *portManager {
	return &portManager{
		min: min, max: max,
		nextTCP: min,
		nextUDP: min,
		usedTCP: make(map[int]bool),
		usedUDP: make(map[int]bool),
		tcp:     make(map[int]net.Listener),
		udp:     make(map[int]*net.UDPConn),
	}
}

func (pm *portManager) used(proto string) map[int]bool {
	if proto == "udp" {
		return pm.usedUDP
	}
	return pm.usedTCP
}

// reserve marks a port used. want != 0 asks for a specific port; 0 picks the
// next free port starting from the rotating cursor in O(1) amortized time.
func (pm *portManager) reserve(proto string, want int) (int, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	used := pm.used(proto)
	if want != 0 {
		if want < pm.min || want > pm.max || used[want] {
			return 0, errPortUnavailable
		}
		used[want] = true
		return want, nil
	}
	span := pm.max - pm.min + 1
	if span <= 0 {
		return 0, errPortUnavailable
	}
	cursor := &pm.nextTCP
	if proto == "udp" {
		cursor = &pm.nextUDP
	}
	start := *cursor
	if start < pm.min || start > pm.max {
		start = pm.min
	}
	for i := 0; i < span; i++ {
		p := pm.min + ((start - pm.min + i) % span)
		if !used[p] {
			used[p] = true
			*cursor = pm.min + ((p - pm.min + 1) % span)
			return p, nil
		}
	}
	return 0, errPortUnavailable
}

func (pm *portManager) setTCP(port int, ln net.Listener) {
	pm.mu.Lock()
	pm.tcp[port] = ln
	pm.mu.Unlock()
}

func (pm *portManager) setUDP(port int, uc *net.UDPConn) {
	pm.mu.Lock()
	pm.udp[port] = uc
	pm.mu.Unlock()
}

// release frees a port and closes its listener/conn if open.
func (pm *portManager) release(proto string, port int) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	delete(pm.used(proto), port)
	if proto == "udp" {
		if uc, ok := pm.udp[port]; ok {
			_ = uc.Close()
			delete(pm.udp, port)
		}
		return
	}
	if ln, ok := pm.tcp[port]; ok {
		_ = ln.Close()
		delete(pm.tcp, port)
	}
}

func (pm *portManager) closeAll() {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for _, ln := range pm.tcp {
		_ = ln.Close()
	}
	for _, uc := range pm.udp {
		_ = uc.Close()
	}
	pm.tcp = make(map[int]net.Listener)
	pm.udp = make(map[int]*net.UDPConn)
}

// openPort reserves a port and starts the matching public listener.
func (s *Server) openPort(proto string, want int, bt *boundTunnel) (int, error) {
	if proto == "udp" {
		return s.openUDPPort(want, bt)
	}
	return s.openTCPPort(want, bt)
}

// openLeasedPort allocates a port and binds it in the shared registry.
// When TRQSH_PUBLIC_HOST is configured, each regional edge owns its own
// independent port namespace (keyed by edgeID), so allocation is O(1) local
// without cross-region collisions.
func (s *Server) openLeasedPort(ctx context.Context, typ string, want int, bt *boundTunnel, owner Binding) (int, error) {
	regProto := s.portRouteProto(typ)
	if s.cfg.PublicHost != "" {
		port, err := s.openPort(typ, want, bt)
		if err != nil {
			return 0, err
		}
		if err := s.reg.Bind(ctx, Route{Proto: regProto, Port: port}, owner, s.edgeTTL()); err != nil {
			s.ports.release(typ, port)
			if errors.Is(err, errRouteOwned) {
				return 0, errPortUnavailable
			}
			return 0, err
		}
		return port, nil
	}
	first, last := s.ports.min, s.ports.max
	if want != 0 {
		first, last = want, want
	}
	for candidate := first; candidate <= last; candidate++ {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		port, err := s.openPort(typ, candidate, bt)
		if err != nil {
			if want != 0 {
				return 0, err
			}
			continue
		}
		err = s.reg.Bind(ctx, Route{Proto: regProto, Port: port}, owner, s.edgeTTL())
		if err == nil {
			return port, nil
		}
		s.ports.release(typ, port)
		if !errors.Is(err, errRouteOwned) {
			return 0, err
		}
		if want != 0 {
			return 0, errPortUnavailable
		}
	}
	return 0, errPortUnavailable
}

func (s *Server) openTCPPort(want int, bt *boundTunnel) (int, error) {
	port, err := s.ports.reserve("tcp", want)
	if err != nil {
		return 0, err
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		s.ports.release("tcp", port)
		return 0, err
	}
	s.ports.setTCP(port, ln)
	s.log.Info("tcp tunnel port up", "port", port)
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.acceptTCPTunnel(ln, port, bt) }()
	return port, nil
}

func (s *Server) acceptTCPTunnel(ln net.Listener, port int, owner *boundTunnel) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return // listener closed on release
		}
		bt := s.hub.LookupPort("tcp", port)
		if bt == nil && owner != nil && !owner.released.Load() {
			bt = owner
		}
		if bt == nil {
			_ = c.Close()
			continue
		}
		s.wg.Add(1)
		go func() { defer s.wg.Done(); s.weldRawConn(c, bt, "tcp") }()
	}
}

// weldRawConn welds a raw public TCP conn to a fresh agent data stream.
func (s *Server) weldRawConn(c net.Conn, bt *boundTunnel, ptype string) {
	if !bt.allowsRemote(c.RemoteAddr().String()) {
		s.metrics.Errors.WithLabelValues("ip_denied").Inc()
		_ = c.Close()
		return
	}
	init := &proto.StreamInit{
		ClientTunnelId: bt.clientTunnelID,
		RemoteAddr:     c.RemoteAddr().String(),
		Proto:          ptype,
	}
	octx, cancel := context.WithTimeout(context.Background(), openStreamTimeout)
	st, err := bt.session.openDataStream(octx, init)
	cancel()
	if err != nil {
		s.metrics.Errors.WithLabelValues("open_stream").Inc()
		_ = c.Close()
		return
	}
	s.metrics.StreamsOpened.WithLabelValues(ptype).Inc()
	s.recordUsage(bt, 0, 0, 1)
	up, down := rawJoin(c, c, st, s.meter(bt))
	s.metrics.countBytes(up, down)
}
