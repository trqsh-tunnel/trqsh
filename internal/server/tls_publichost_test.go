package server

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func TestAllowTLSNamePublicHost(t *testing.T) {
	cfg := DefaultConfig()
	cfg.BaseDomain = "trqsh.uz"
	cfg.PublicHost = "eu.edge.trqsh.uz"
	cfg.MetricsAddr = ""
	srv, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if !srv.allowTLSName(ctx, "eu.edge.trqsh.uz") {
		t.Fatal("expected PublicHost eu.edge.trqsh.uz to be allowed for TLS issuance")
	}
	if !srv.allowTLSName(ctx, "EU.EDGE.TRQSH.UZ.") {
		t.Fatal("expected case-insensitive PublicHost with trailing dot to be allowed")
	}
	if srv.allowTLSName(ctx, "random.edge.trqsh.uz") {
		t.Fatal("unexpected TLS allowance for unrelated subdomain")
	}
}
