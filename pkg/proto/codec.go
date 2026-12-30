package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"google.golang.org/protobuf/proto"
)

const maxPooledFrameBuf = 64 << 10 // 64 KiB

var frameBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 4096)
		return &b
	},
}

// MaxFrameSize bounds a single length-prefixed control or stream-init frame,
// guarding against a malicious or corrupt length prefix.
const MaxFrameSize = 1 << 20 // 1 MiB

// ErrFrameTooLarge is returned when a frame's declared length exceeds MaxFrameSize.
var ErrFrameTooLarge = errors.New("trqsh/proto: frame exceeds MaxFrameSize")

// WriteMsg writes a length-prefixed Envelope: a uint32 big-endian length
// followed by the marshaled protobuf bytes.
func WriteMsg(w io.Writer, m *Envelope) error { return writeFramed(w, m) }

// ReadMsg reads a single length-prefixed Envelope written by WriteMsg.
func ReadMsg(r io.Reader) (*Envelope, error) {
	m := &Envelope{}
	if err := readFramed(r, m); err != nil {
		return nil, err
	}
	return m, nil
}

// WriteStreamInit writes the single StreamInit header frame that precedes the
// raw bytes on a data stream.
func WriteStreamInit(w io.Writer, s *StreamInit) error { return writeFramed(w, s) }

// ReadStreamInit reads the StreamInit header frame from the front of a data stream.
func ReadStreamInit(r io.Reader) (*StreamInit, error) {
	s := &StreamInit{}
	if err := readFramed(r, s); err != nil {
		return nil, err
	}
	return s, nil
}

func appendProtoMessageFrame(dst []byte, m proto.Message) ([]byte, error) {
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0)
	var err error
	dst, err = proto.MarshalOptions{}.MarshalAppend(dst, m)
	if err != nil {
		return dst, fmt.Errorf("trqsh/proto: marshal: %w", err)
	}
	payloadLen := len(dst) - start - 4
	if payloadLen > MaxFrameSize {
		return dst, ErrFrameTooLarge
	}
	binary.BigEndian.PutUint32(dst[start:start+4], uint32(payloadLen)) // #nosec G115 -- payloadLen <= MaxFrameSize (1 MiB), checked above
	return dst, nil
}

func writeFramed(w io.Writer, m proto.Message) error {
	bp := frameBufPool.Get().(*[]byte)
	buf, err := appendProtoMessageFrame((*bp)[:0], m)
	if err == nil {
		_, err = w.Write(buf)
	}
	if cap(buf) <= maxPooledFrameBuf {
		*bp = buf[:0]
		frameBufPool.Put(bp)
	}
	return err
}

func readFramed(r io.Reader, m proto.Message) error {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrameSize {
		return ErrFrameTooLarge
	}
	if n == 0 {
		return proto.Unmarshal(nil, m)
	}
	if n <= maxPooledFrameBuf {
		bp := frameBufPool.Get().(*[]byte)
		buf := *bp
		if cap(buf) < int(n) {
			buf = make([]byte, n)
		} else {
			buf = buf[:n]
		}
		_, err := io.ReadFull(r, buf)
		if err == nil {
			err = proto.Unmarshal(buf, m)
		}
		if cap(buf) <= maxPooledFrameBuf {
			*bp = buf[:0]
			frameBufPool.Put(bp)
		}
		return err
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return err
	}
	return proto.Unmarshal(buf, m)
}
