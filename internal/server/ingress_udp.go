package server

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trqsh-uz/trqsh/pkg/proto"
	"github.com/trqsh-uz/trqsh/pkg/tunnel"
)

// UDP datagrams use RFC 9221 unreliable QUIC datagrams whenever the agent
// session supports DatagramSession and the payload fits within the path MTU,
// eliminating head-of-line blocking for gaming, VoIP, WebRTC, and WireGuard.
// Oversized packets and TCP/WebSocket sessions transparently use a single-write
// uint16-length-prefixed stream frame.
const (
	udpIdleTimeout       = 60 * time.Second
	maxUDPFlowsPerTunnel = 1024
	udpFlowQueueDepth    = 64
	udpSocketBufferBytes = 4 << 20 // 4 MiB per UDP tunnel listener
)

var udpFramePool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 2048)
		return &b
	},
}

type udpFlow struct {
	key          string
	addr         *net.UDPAddr
	uc           *net.UDPConn
	bt           *boundTunnel
	flowID       uint64
	sendCh       chan []byte
	closeOnce    sync.Once
	closed       chan struct{}
	streamMu     sync.Mutex
	stream       tunnel.Stream
	dgramReady   atomic.Bool
	lastSeenNano atomic.Int64
}

func (f *udpFlow) touch() {
	f.lastSeenNano.Store(time.Now().UnixNano())
}

func (f *udpFlow) lastSeen() time.Time {
	return time.Unix(0, f.lastSeenNano.Load())
}

func (f *udpFlow) close() {
	f.closeOnce.Do(func() {
		close(f.closed)
		if f.bt != nil && f.bt.session != nil && f.flowID != 0 {
			f.bt.session.unregisterUDPFlow(f.flowID)
		}
		f.streamMu.Lock()
		st := f.stream
		f.streamMu.Unlock()
		if st != nil {
			_ = st.Close()
		}
	})
}

func (s *Server) openUDPPort(want int, bt *boundTunnel) (int, error) {
	port, err := s.ports.reserve("udp", want)
	if err != nil {
		return 0, err
	}
	uc, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		s.ports.release("udp", port)
		return 0, err
	}
	_ = uc.SetReadBuffer(udpSocketBufferBytes)
	_ = uc.SetWriteBuffer(udpSocketBufferBytes)
	s.ports.setUDP(port, uc)
	s.log.Info("udp tunnel port up", "port", port)
	s.wg.Add(1)
	go func() { defer s.wg.Done(); s.serveUDPTunnel(uc, port, bt) }()
	return port, nil
}

func (s *Server) serveUDPTunnel(uc *net.UDPConn, port int, owner *boundTunnel) {
	flows := make(map[string]*udpFlow)
	var mu sync.Mutex

	removeFlow := func(key string, f *udpFlow) {
		mu.Lock()
		if flows[key] == f {
			delete(flows, key)
		}
		mu.Unlock()
		f.close()
	}

	// Ensure every flow stream and datagram route is torn down when the tunnel
	// port closes so agent goroutines/sockets never leak.
	defer func() {
		mu.Lock()
		snapshot := make([]*udpFlow, 0, len(flows))
		for k, f := range flows {
			snapshot = append(snapshot, f)
			delete(flows, k)
		}
		mu.Unlock()
		for _, f := range snapshot {
			f.close()
		}
	}()

	// Idle sweeper.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(udpIdleTimeout / 2)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				now := time.Now()
				var stale []*udpFlow
				mu.Lock()
				for k, f := range flows {
					if now.Sub(f.lastSeen()) > udpIdleTimeout {
						delete(flows, k)
						stale = append(stale, f)
					}
				}
				mu.Unlock()
				for _, f := range stale {
					f.close()
				}
			}
		}
	}()

	buf := make([]byte, 65535)
	for {
		n, addr, err := uc.ReadFromUDP(buf)
		if err != nil {
			return // conn closed on release
		}
		bt := s.hub.LookupPort("udp", port)
		if bt == nil && owner != nil && !owner.released.Load() {
			bt = owner
		}
		if bt == nil {
			continue
		}
		key := addr.String()
		if !bt.allowsRemote(key) {
			s.metrics.Errors.WithLabelValues("ip_denied").Inc()
			continue
		}

		mu.Lock()
		f := flows[key]
		isNew := false
		if f == nil {
			// Cap per-tunnel flows so spoofed source ports cannot exhaust QUIC streams.
			if len(flows) >= maxUDPFlowsPerTunnel {
				var oldestKey string
				var oldest *udpFlow
				for k, cand := range flows {
					if oldest == nil || cand.lastSeenNano.Load() < oldest.lastSeenNano.Load() {
						oldestKey, oldest = k, cand
					}
				}
				if oldest != nil {
					delete(flows, oldestKey)
					go oldest.close()
				}
			}
			f = &udpFlow{
				key:    key,
				addr:   addr,
				uc:     uc,
				bt:     bt,
				sendCh: make(chan []byte, udpFlowQueueDepth),
				closed: make(chan struct{}),
			}
			f.touch()
			if bt.session.dgramSess != nil {
				f.flowID = bt.session.registerUDPFlow(f)
			}
			flows[key] = f
			isNew = true
		} else {
			f.touch()
		}
		mu.Unlock()

		if isNew {
			// Record 1 request per new UDP flow (not per packet) and open the
			// agent stream asynchronously so ReadFromUDP never stalls.
			s.recordUsage(bt, 0, 0, 1)
			go s.runUDPFlow(f, removeFlow)
		}

		// Fast path: when QUIC datagrams are active and payload fits MTU,
		// transmit immediately without queuing onto the reliable stream.
		ds := bt.session.dgramSess
		if ds != nil && f.dgramReady.Load() && n+tunnel.DatagramHeaderSize <= ds.MaxDatagramPayloadSize() {
			bp := udpFramePool.Get().(*[]byte)
			frame := tunnel.EncodeUDPDatagram(*bp, f.flowID, buf[:n])
			err := ds.SendDatagram(frame)
			if cap(frame) <= 4096 {
				*bp = frame[:0]
				udpFramePool.Put(bp)
			}
			if err == nil {
				s.metrics.countBytes(int64(n), 0)
				s.recordUsage(bt, int64(n), 0, 0)
				continue
			}
			// Fall through to stream path on DatagramTooLargeError or transient error.
		}

		// Queue copy for stream delivery (tail-drop under backpressure so one
		// slow flow never stalls the entire UDP port).
		pkt := make([]byte, n)
		copy(pkt, buf[:n])
		select {
		case f.sendCh <- pkt:
		default:
		}
	}
}

func (s *Server) runUDPFlow(f *udpFlow, removeFlow func(string, *udpFlow)) {
	defer removeFlow(f.key, f)

	init := &proto.StreamInit{
		ClientTunnelId: f.bt.clientTunnelID,
		RemoteAddr:     f.key,
		Proto:          "udp",
	}
	if f.flowID != 0 {
		init.Meta = map[string]string{"dgram_flow": strconv.FormatUint(f.flowID, 10)}
	}

	octx, cancel := context.WithTimeout(context.Background(), openStreamTimeout)
	st, err := f.bt.session.openDataStream(octx, init)
	cancel()
	if err != nil {
		s.metrics.Errors.WithLabelValues("open_stream").Inc()
		return
	}
	s.metrics.StreamsOpened.WithLabelValues("udp").Inc()

	f.streamMu.Lock()
	select {
	case <-f.closed:
		f.streamMu.Unlock()
		_ = st.Close()
		return
	default:
		f.stream = st
	}
	f.streamMu.Unlock()

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		s.udpReadBack(f, st)
	}()

	for {
		select {
		case <-f.closed:
			return
		case <-readDone:
			return
		case payload := <-f.sendCh:
			if err := writeUDPFrame(st, payload); err != nil {
				return
			}
			s.metrics.countBytes(int64(len(payload)), 0)
			s.recordUsage(f.bt, int64(len(payload)), 0, 0)
		}
	}
}

// writeUDPFrame writes [uint16 len][payload] in a single Write() call using a
// pooled buffer, avoiding two separate stream frames per datagram.
func writeUDPFrame(st tunnel.Stream, payload []byte) error {
	need := 2 + len(payload)
	bp := udpFramePool.Get().(*[]byte)
	buf := *bp
	if cap(buf) < need {
		buf = make([]byte, need)
	} else {
		buf = buf[:need]
	}
	binary.BigEndian.PutUint16(buf[:2], uint16(len(payload))) // #nosec G115 -- payload <= 65535 (ReadFromUDP bound)
	copy(buf[2:], payload)
	_, err := st.Write(buf)
	if cap(buf) <= 8192 {
		*bp = buf[:0]
		udpFramePool.Put(bp)
	}
	return err
}

// udpReadBack reads framed datagrams from the agent stream and sends them to the
// public client. A zero-length frame signals that the agent registered the
// flow's RFC 9221 QUIC datagram route and is ready to receive datagrams.
func (s *Server) udpReadBack(f *udpFlow, st tunnel.Stream) {
	var hdr [2]byte
	buf := make([]byte, 65535)
	for {
		if _, err := io.ReadFull(st, hdr[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(hdr[:]))
		if n == 0 {
			if f.flowID != 0 {
				f.dgramReady.Store(true)
			}
			continue
		}
		if _, err := io.ReadFull(st, buf[:n]); err != nil {
			return
		}
		f.touch()
		if _, err := f.uc.WriteToUDP(buf[:n], f.addr); err != nil {
			return
		}
		s.metrics.countBytes(0, int64(n))
		s.recordUsage(f.bt, 0, int64(n), 0)
	}
}

// serveDatagrams receives RFC 9221 QUIC datagrams from an agent and dispatches
// them straight back to the public UDP client without stream framing or HOL blocking.
func (s *Server) serveDatagrams(ctx context.Context, a *agentSession) {
	ds := a.dgramSess
	if ds == nil {
		return
	}
	for {
		frame, err := ds.ReceiveDatagram(ctx)
		if err != nil {
			return
		}
		flowID, payload, err := tunnel.DecodeUDPDatagram(frame)
		if err != nil {
			continue
		}
		f := a.lookupUDPFlow(flowID)
		if f == nil {
			continue
		}
		f.touch()
		if _, err := f.uc.WriteToUDP(payload, f.addr); err != nil {
			continue
		}
		s.metrics.countBytes(0, int64(len(payload)))
		s.recordUsage(f.bt, 0, int64(len(payload)), 0)
	}
}
