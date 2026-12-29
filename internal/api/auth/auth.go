// Package auth implements the control-plane authentication: JWT sessions for
// the dashboard, API keys (argon2id-hashed) for agents, an OAuth provider
// abstraction, and a device flow for the CLI/GUI.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/trqsh-uz/trqsh/internal/api/store"
)

const (
	apiKeyVerifyCacheTTL   = 60 * time.Second
	apiKeyVerifyCacheMax   = 4096
	apiKeyTouchDebounceTTL = 60 * time.Second
)

type apiKeyVerifyEntry struct {
	mac         [sha256.Size]byte
	expiresAt   time.Time
	lastTouched time.Time
}

// Errors surfaced by the auth layer.
var (
	ErrUnauthorized = errors.New("auth: unauthorized")
	ErrKeyRevoked   = errors.New("auth: api key revoked")
	// ErrOrgSuspended is returned for a valid key whose org an admin suspended.
	ErrOrgSuspended = errors.New("auth: org suspended")
)

// Auth bundles the JWT signer and the store used to resolve identities.
type Auth struct {
	store      store.Store
	secret     []byte
	accessTTL  time.Duration
	refreshTTL time.Duration
	devices    DeviceStore
	revoker    Revoker

	// Short-lived in-memory proof cache for already-verified Argon2id API keys
	// keyed by an ephemeral per-process HMAC secret. Prevents 64 MiB Argon2id
	// memory spikes on repeated CheckBind calls while still checking revocation
	// and org suspension fresh from the store on every call.
	verifyKey   [32]byte
	verifyMu    sync.RWMutex
	verifyCache map[string]apiKeyVerifyEntry
}

// New builds an Auth manager. secret signs JWTs (HS256).
func New(st store.Store, secret string) *Auth {
	a := &Auth{
		store:       st,
		secret:      []byte(secret),
		accessTTL:   1 * time.Hour,
		refreshTTL:  30 * 24 * time.Hour,
		devices:     newDeviceStore(),
		revoker:     newMemRevoker(),
		verifyCache: make(map[string]apiKeyVerifyEntry),
	}
	_, _ = rand.Read(a.verifyKey[:])
	return a
}

// Claims are the JWT claims carried in a session token.
type Claims struct {
	OrgID string `json:"org"`
	Kind  string `json:"knd"` // "access" | "refresh"
	jwt.RegisteredClaims
}

// Tokens is an access/refresh pair.
type Tokens struct {
	Access    string `json:"access_token"`
	Refresh   string `json:"refresh_token"`
	ExpiresIn int    `json:"expires_in"`
	TokenType string `json:"token_type"`
}

// IssueTokens mints an access+refresh pair for a user's active org.
func (a *Auth) IssueTokens(userID, orgID string) (Tokens, error) {
	access, err := a.sign(userID, orgID, "access", a.accessTTL)
	if err != nil {
		return Tokens{}, err
	}
	refresh, err := a.sign(userID, orgID, "refresh", a.refreshTTL)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{
		Access:    access,
		Refresh:   refresh,
		ExpiresIn: int(a.accessTTL.Seconds()),
		TokenType: "Bearer",
	}, nil
}

func (a *Auth) sign(userID, orgID, kind string, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := Claims{
		OrgID: orgID,
		Kind:  kind,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        newJTI(), // unique per token, so a refresh token can be revoked
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			Issuer:    "trqsh-api",
			Audience:  jwt.ClaimStrings{"trqsh-host-session-v2"},
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.secret)
}

// newJTI returns a 128-bit random token identifier (the JWT "jti" claim).
func newJTI() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ParseToken verifies a JWT and returns its claims.
func (a *Auth) ParseToken(token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return a.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("trqsh-api"), jwt.WithAudience("trqsh-host-session-v2"), jwt.WithExpirationRequired())
	if err != nil {
		return nil, ErrUnauthorized
	}
	return claims, nil
}

// Refresh exchanges a valid refresh token for a fresh token pair.
func (a *Auth) Refresh(refreshToken string) (Tokens, error) {
	claims, err := a.ParseToken(refreshToken)
	if err != nil {
		return Tokens{}, err
	}
	if claims.Kind != "refresh" {
		return Tokens{}, ErrUnauthorized
	}
	// Reject a refresh token that was revoked (logout / session kill) so it can
	// no longer mint fresh access tokens even though its signature is still valid.
	if a.revoker.IsRevoked(claims.ID) {
		return Tokens{}, ErrUnauthorized
	}
	return a.IssueTokens(claims.Subject, claims.OrgID)
}

// RevokeRefresh invalidates a refresh token server-side (logout / session kill):
// it parses the token and, if it is a still-valid refresh token, records its jti
// as revoked until it would have expired anyway. A malformed, expired, or
// non-refresh token is a no-op — there is nothing left to revoke, and logout
// must not error on a stale token.
func (a *Auth) RevokeRefresh(refreshToken string) {
	claims, err := a.ParseToken(refreshToken)
	if err != nil || claims.Kind != "refresh" || claims.ID == "" || claims.ExpiresAt == nil {
		return
	}
	if ttl := time.Until(claims.ExpiresAt.Time); ttl > 0 {
		a.revoker.Revoke(claims.ID, ttl)
	}
}

// Store exposes the backing store for handlers that need it.
func (a *Auth) Store() store.Store { return a.store }

// Devices exposes the device-flow store.
func (a *Auth) Devices() DeviceStore { return a.devices }

// SetDevices swaps the device-flow store — used to install a Redis-backed
// DeviceStore (internal/api) in place of the in-process default New builds,
// when the deployment runs more than one API replica.
func (a *Auth) SetDevices(d DeviceStore) { a.devices = d }

// SetRevoker swaps the refresh-token revocation store — used to install a
// Redis-backed Revoker (internal/api) in place of the in-process default New
// builds, so a logout on one API replica invalidates the refresh token on all
// of them.
func (a *Auth) SetRevoker(r Revoker) { a.revoker = r }

func (a *Auth) computeVerifyMAC(raw, hash string) [sha256.Size]byte {
	mac := hmac.New(sha256.New, a.verifyKey[:])
	_, _ = mac.Write([]byte(raw))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(hash))
	var out [sha256.Size]byte
	copy(out[:], mac.Sum(nil))
	return out
}

// AuthenticateAPIKey validates a raw API key and returns the owning org and key.
func (a *Auth) AuthenticateAPIKey(ctx context.Context, raw string) (store.APIKey, error) {
	prefix, ok := KeyPrefix(raw)
	if !ok {
		return store.APIKey{}, ErrUnauthorized
	}
	k, err := a.store.GetAPIKeyByPrefix(ctx, prefix)
	if err != nil {
		return store.APIKey{}, ErrUnauthorized
	}
	if k.RevokedAt != nil {
		return store.APIKey{}, ErrKeyRevoked
	}

	now := time.Now()
	wantMAC := a.computeVerifyMAC(raw, k.Hash)
	verified := false
	shouldTouch := true

	a.verifyMu.RLock()
	if e, hit := a.verifyCache[k.ID]; hit && now.Before(e.expiresAt) {
		if subtle.ConstantTimeCompare(e.mac[:], wantMAC[:]) == 1 {
			verified = true
			if now.Sub(e.lastTouched) < apiKeyTouchDebounceTTL {
				shouldTouch = false
			}
		}
	}
	a.verifyMu.RUnlock()

	if !verified {
		if !VerifyKey(raw, k.Hash) {
			return store.APIKey{}, ErrUnauthorized
		}
	}
	// Checked after the secret so an unauthenticated caller cannot probe which
	// orgs are suspended. An org that cannot be read fails closed.
	org, err := a.store.GetOrg(ctx, k.OrgID)
	if err != nil {
		return store.APIKey{}, ErrUnauthorized
	}
	if org.SuspendedAt != nil {
		return store.APIKey{}, ErrOrgSuspended
	}
	if shouldTouch {
		_ = a.store.TouchAPIKey(ctx, k.ID, now)
	}
	if !verified || shouldTouch {
		a.verifyMu.Lock()
		if len(a.verifyCache) >= apiKeyVerifyCacheMax {
			for id, e := range a.verifyCache {
				if !now.Before(e.expiresAt) {
					delete(a.verifyCache, id)
				}
			}
			if len(a.verifyCache) >= apiKeyVerifyCacheMax {
				a.verifyCache = make(map[string]apiKeyVerifyEntry)
			}
		}
		lastTouched := now
		if !shouldTouch {
			if e, hit := a.verifyCache[k.ID]; hit {
				lastTouched = e.lastTouched
			}
		}
		a.verifyCache[k.ID] = apiKeyVerifyEntry{
			mac:         wantMAC,
			expiresAt:   now.Add(apiKeyVerifyCacheTTL),
			lastTouched: lastTouched,
		}
		a.verifyMu.Unlock()
	}
	return k, nil
}
