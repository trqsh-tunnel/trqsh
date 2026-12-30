package proto

import (
	"bytes"
	"net/http"
	"testing"
)

func TestHTTPFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	init := &StreamInit{
		ClientTunnelId: "ct_123",
		RemoteAddr:     "203.0.113.5:54321",
		Proto:          "http-bin",
		Meta:           map[string]string{"host": "app.trqsh.uz", "request_id": "req_1"},
	}
	reqMeta := &HTTPRequestMeta{
		Method:        "POST",
		RequestURI:    "/api/v1/items?a=1&b=2",
		Host:          "app.trqsh.uz",
		ContentLength: 12,
		Headers: http.Header{
			"Content-Type":    []string{"application/json"},
			"Accept-Encoding": []string{"gzip, br"},
			"X-Multi":         []string{"one", "two"},
		},
	}
	if err := WriteStreamInitAndHTTPRequest(&buf, init, reqMeta); err != nil {
		t.Fatalf("WriteStreamInitAndHTTPRequest: %v", err)
	}
	gotInit, err := ReadStreamInit(&buf)
	if err != nil {
		t.Fatalf("ReadStreamInit: %v", err)
	}
	if gotInit.ClientTunnelId != init.ClientTunnelId || gotInit.Proto != "http-bin" {
		t.Fatalf("StreamInit mismatch: %+v", gotInit)
	}
	gotReq, err := ReadHTTPRequestMeta(&buf)
	if err != nil {
		t.Fatalf("ReadHTTPRequestMeta: %v", err)
	}
	if gotReq.Method != "POST" || gotReq.RequestURI != reqMeta.RequestURI || gotReq.Host != reqMeta.Host || gotReq.ContentLength != 12 {
		t.Fatalf("HTTPRequestMeta mismatch: %+v", gotReq)
	}
	if len(gotReq.Headers["X-Multi"]) != 2 || gotReq.Headers.Get("Content-Type") != "application/json" {
		t.Fatalf("HTTPRequestMeta headers mismatch: %+v", gotReq.Headers)
	}

	buf.Reset()
	respMeta := &HTTPResponseMeta{
		StatusCode:    200,
		ContentLength: -1,
		Headers: http.Header{
			"Content-Type":     []string{"text/html; charset=utf-8"},
			"Content-Encoding": []string{"gzip"},
			"Set-Cookie":       []string{"a=1", "b=2"},
		},
	}
	if err := WriteHTTPResponseMeta(&buf, respMeta); err != nil {
		t.Fatalf("WriteHTTPResponseMeta: %v", err)
	}
	gotResp, err := ReadHTTPResponseMeta(&buf)
	if err != nil {
		t.Fatalf("ReadHTTPResponseMeta: %v", err)
	}
	if gotResp.StatusCode != 200 || gotResp.ContentLength != -1 {
		t.Fatalf("HTTPResponseMeta mismatch: %+v", gotResp)
	}
	if len(gotResp.Headers["Set-Cookie"]) != 2 || gotResp.Headers.Get("Content-Encoding") != "gzip" {
		t.Fatalf("HTTPResponseMeta headers mismatch: %+v", gotResp.Headers)
	}
}
