package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api/store"
)

func TestAuthenticateAPIKeyCacheAndImmediateRevocation(t *testing.T) {
	st := store.NewMemStore()
	ctx := context.Background()
	_, err := st.CreateUser(ctx, store.User{Email: "cache@example.com", Name: "Cache User"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	org, err := st.CreateOrg(ctx, store.Org{Name: "Cache Org", Plan: "pro"})
	if err != nil {
		t.Fatalf("CreateOrg: %v", err)
	}
	gen, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey: %v", err)
	}
	key, err := st.CreateAPIKey(ctx, store.APIKey{
		OrgID:  org.ID,
		Name:   "primary",
		Prefix: gen.Prefix,
		Hash:   gen.Hash,
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	a := New(st, "test-jwt-secret")

	// First call runs Argon2id and populates the HMAC proof cache.
	got, err := a.AuthenticateAPIKey(ctx, gen.Full)
	if err != nil || got.ID != key.ID {
		t.Fatalf("first AuthenticateAPIKey = (%v, %v)", got, err)
	}

	// Second call hits the cache (fast path) and still rejects wrong secrets.
	start := time.Now()
	got2, err := a.AuthenticateAPIKey(ctx, gen.Full)
	elapsed := time.Since(start)
	if err != nil || got2.ID != key.ID {
		t.Fatalf("cached AuthenticateAPIKey = (%v, %v)", got2, err)
	}
	if elapsed > 20*time.Millisecond {
		t.Fatalf("expected cached verification < 20ms, took %v", elapsed)
	}

	// Wrong secret with the same prefix MUST still fail.
	if _, err := a.AuthenticateAPIKey(ctx, gen.Prefix+"_000000000000000000000000000000000000000000000000"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong secret err = %v, want ErrUnauthorized", err)
	}

	// Revoking the key MUST take effect immediately despite the cache.
	if err := st.RevokeAPIKey(ctx, key.ID, org.ID, time.Now()); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}
	if _, err := a.AuthenticateAPIKey(ctx, gen.Full); !errors.Is(err, ErrKeyRevoked) {
		t.Fatalf("revoked key err = %v, want ErrKeyRevoked", err)
	}
}
