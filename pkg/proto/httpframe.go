package proto

import (
	"encoding/binary"
	"errors"
	"io"
	"net/http"
)

// FeatureBinaryHTTP is advertised in Hello.Features when an agent supports
// binary HTTP metadata + raw body streaming on data streams (Proto="http-bin").
// This eliminates HTTP/1.1 text serialization/re-parsing and chunked framing
// overhead on every proxied request/response while staying backwards-compatible
// with older agents that use HTTP/1.1 text on data streams.
const FeatureBinaryHTTP = "http-bin"

// HTTPRequestMeta carries the request head over a binary HTTP data stream.
// The raw request body (if ContentLength != 0) immediately follows this frame.
type HTTPRequestMeta struct {
	Method        string
	RequestURI    string
	Host          string
	ContentLength int64
	Headers       http.Header
}

// HTTPResponseMeta carries the response head over a binary HTTP data stream.
// The raw response body immediately follows this frame until stream EOF
// (or ContentLength bytes when >= 0).
type HTTPResponseMeta struct {
	StatusCode    int
	ContentLength int64
	Headers       http.Header
}

var errTruncatedHTTPFrame = errors.New("trqsh/proto: truncated binary http frame")

// WriteStreamInitAndHTTPRequest coalesces StreamInit and HTTPRequestMeta into a
// single pooled write so an entire stream open + HTTP request head leaves in
// one QUIC packet instead of multiple unbuffered writes.
func WriteStreamInitAndHTTPRequest(w io.Writer, init *StreamInit, req *HTTPRequestMeta) error {
	bp := frameBufPool.Get().(*[]byte)
	buf := (*bp)[:0]
	var err error
	buf, err = appendProtoMessageFrame(buf, init)
	if err == nil {
		buf, err = appendHTTPRequestMetaFrame(buf, req)
	}
	if err == nil {
		_, err = w.Write(buf)
	}
	if cap(buf) <= maxPooledFrameBuf {
		*bp = buf[:0]
		frameBufPool.Put(bp)
	}
	return err
}

// WriteHTTPRequestMeta writes a single length-prefixed binary HTTPRequestMeta frame.
func WriteHTTPRequestMeta(w io.Writer, req *HTTPRequestMeta) error {
	bp := frameBufPool.Get().(*[]byte)
	buf, err := appendHTTPRequestMetaFrame((*bp)[:0], req)
	if err == nil {
		_, err = w.Write(buf)
	}
	if cap(buf) <= maxPooledFrameBuf {
		*bp = buf[:0]
		frameBufPool.Put(bp)
	}
	return err
}

// ReadHTTPRequestMeta reads a length-prefixed binary HTTPRequestMeta frame.
func ReadHTTPRequestMeta(r io.Reader) (*HTTPRequestMeta, error) {
	payload, recycle, err := readRawFrame(r)
	if err != nil {
		return nil, err
	}
	defer recycle()

	off := 0
	method, ok := readStr(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	uri, ok := readStr(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	host, ok := readStr(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	cl, ok := readVarint(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	hdrs, ok := readHeaders(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	return &HTTPRequestMeta{
		Method:        method,
		RequestURI:    uri,
		Host:          host,
		ContentLength: cl,
		Headers:       hdrs,
	}, nil
}

// WriteHTTPResponseMeta writes a single length-prefixed binary HTTPResponseMeta frame.
func WriteHTTPResponseMeta(w io.Writer, resp *HTTPResponseMeta) error {
	bp := frameBufPool.Get().(*[]byte)
	buf, err := appendHTTPResponseMetaFrame((*bp)[:0], resp)
	if err == nil {
		_, err = w.Write(buf)
	}
	if cap(buf) <= maxPooledFrameBuf {
		*bp = buf[:0]
		frameBufPool.Put(bp)
	}
	return err
}

// ReadHTTPResponseMeta reads a length-prefixed binary HTTPResponseMeta frame.
func ReadHTTPResponseMeta(r io.Reader) (*HTTPResponseMeta, error) {
	payload, recycle, err := readRawFrame(r)
	if err != nil {
		return nil, err
	}
	defer recycle()

	off := 0
	status, ok := readUvarint(payload, &off)
	if !ok || status > 999 {
		return nil, errTruncatedHTTPFrame
	}
	cl, ok := readVarint(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	hdrs, ok := readHeaders(payload, &off)
	if !ok {
		return nil, errTruncatedHTTPFrame
	}
	return &HTTPResponseMeta{
		StatusCode:    int(status),
		ContentLength: cl,
		Headers:       hdrs,
	}, nil
}

func appendHTTPRequestMetaFrame(dst []byte, req *HTTPRequestMeta) ([]byte, error) {
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0)
	dst = appendStr(dst, req.Method)
	dst = appendStr(dst, req.RequestURI)
	dst = appendStr(dst, req.Host)
	dst = binary.AppendVarint(dst, req.ContentLength)
	dst = appendHeaders(dst, req.Headers)
	payloadLen := len(dst) - start - 4
	if payloadLen > MaxFrameSize {
		return dst, ErrFrameTooLarge
	}
	binary.BigEndian.PutUint32(dst[start:start+4], uint32(payloadLen)) // #nosec G115 -- bounded by MaxFrameSize
	return dst, nil
}

func appendHTTPResponseMetaFrame(dst []byte, resp *HTTPResponseMeta) ([]byte, error) {
	start := len(dst)
	dst = append(dst, 0, 0, 0, 0)
	status := resp.StatusCode
	if status < 0 {
		status = 0
	}
	dst = binary.AppendUvarint(dst, uint64(status)) // #nosec G115 -- guarded non-negative above
	dst = binary.AppendVarint(dst, resp.ContentLength)
	dst = appendHeaders(dst, resp.Headers)
	payloadLen := len(dst) - start - 4
	if payloadLen > MaxFrameSize {
		return dst, ErrFrameTooLarge
	}
	binary.BigEndian.PutUint32(dst[start:start+4], uint32(payloadLen)) // #nosec G115 -- bounded by MaxFrameSize
	return dst, nil
}

func readRawFrame(r io.Reader) ([]byte, func(), error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, func() {}, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrameSize {
		return nil, func() {}, ErrFrameTooLarge
	}
	if n == 0 {
		return nil, func() {}, nil
	}
	if n <= maxPooledFrameBuf {
		bp := frameBufPool.Get().(*[]byte)
		buf := *bp
		if cap(buf) < int(n) {
			buf = make([]byte, n)
		} else {
			buf = buf[:n]
		}
		if _, err := io.ReadFull(r, buf); err != nil {
			if cap(buf) <= maxPooledFrameBuf {
				*bp = buf[:0]
				frameBufPool.Put(bp)
			}
			return nil, func() {}, err
		}
		return buf, func() {
			if cap(buf) <= maxPooledFrameBuf {
				*bp = buf[:0]
				frameBufPool.Put(bp)
			}
		}, nil
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, func() {}, err
	}
	return buf, func() {}, nil
}

func appendStr(dst []byte, s string) []byte {
	dst = binary.AppendUvarint(dst, uint64(len(s))) // #nosec G115 -- len(s) is non-negative
	return append(dst, s...)
}

func readStr(buf []byte, off *int) (string, bool) {
	n, ok := readUvarint(buf, off)
	rem := len(buf) - *off
	if !ok || rem < 0 || n > uint64(rem) { // #nosec G115 -- rem >= 0 checked above
		return "", false
	}
	end := *off + int(n) // #nosec G115 -- bounded by rem <= MaxFrameSize
	s := string(buf[*off:end])
	*off = end
	return s, true
}

func appendHeaders(dst []byte, h http.Header) []byte {
	count := 0
	for _, vv := range h {
		count += len(vv)
	}
	dst = binary.AppendUvarint(dst, uint64(count)) // #nosec G115 -- count is non-negative
	for k, vv := range h {
		for _, v := range vv {
			dst = appendStr(dst, k)
			dst = appendStr(dst, v)
		}
	}
	return dst
}

func readHeaders(buf []byte, off *int) (http.Header, bool) {
	count, ok := readUvarint(buf, off)
	if !ok || count > 4096 {
		return nil, false
	}
	h := make(http.Header, int(count)) // #nosec G115 -- bounded by 4096
	for i := uint64(0); i < count; i++ {
		k, ok := readStr(buf, off)
		if !ok {
			return nil, false
		}
		v, ok := readStr(buf, off)
		if !ok {
			return nil, false
		}
		h[k] = append(h[k], v)
	}
	return h, true
}

func readUvarint(buf []byte, off *int) (uint64, bool) {
	v, n := binary.Uvarint(buf[*off:])
	if n <= 0 {
		return 0, false
	}
	*off += n
	return v, true
}

func readVarint(buf []byte, off *int) (int64, bool) {
	v, n := binary.Varint(buf[*off:])
	if n <= 0 {
		return 0, false
	}
	*off += n
	return v, true
}
