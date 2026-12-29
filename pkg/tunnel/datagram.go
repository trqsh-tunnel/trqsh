package tunnel

import (
	"encoding/binary"
	"errors"
)

// DatagramHeaderSize is the compact binary prefix on RFC 9221 QUIC datagrams
// carrying UDP tunnel payloads: [0x54, 0x55 ('T','U')][flowID uint64 BE].
const DatagramHeaderSize = 10

const (
	dgramMagic0 byte = 'T'
	dgramMagic1 byte = 'U'
)

// ErrInvalidDatagram is returned when a received QUIC datagram is too short or
// does not carry the expected UDP magic header.
var ErrInvalidDatagram = errors.New("tunnel: invalid udp datagram frame")

// EncodeUDPDatagram writes [magic][flowID][payload] into dst (growing dst if
// needed) and returns the encoded slice.
func EncodeUDPDatagram(dst []byte, flowID uint64, payload []byte) []byte {
	need := DatagramHeaderSize + len(payload)
	if cap(dst) < need {
		dst = make([]byte, need)
	} else {
		dst = dst[:need]
	}
	dst[0] = dgramMagic0
	dst[1] = dgramMagic1
	binary.BigEndian.PutUint64(dst[2:10], flowID)
	copy(dst[10:], payload)
	return dst
}

// DecodeUDPDatagram parses a framed QUIC UDP datagram and returns its flowID
// and payload slice (aliasing frame).
func DecodeUDPDatagram(frame []byte) (uint64, []byte, error) {
	if len(frame) < DatagramHeaderSize || frame[0] != dgramMagic0 || frame[1] != dgramMagic1 {
		return 0, nil, ErrInvalidDatagram
	}
	flowID := binary.BigEndian.Uint64(frame[2:10])
	return flowID, frame[10:], nil
}
