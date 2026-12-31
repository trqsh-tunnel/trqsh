package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trqsh-uz/trqsh/internal/api"
	"github.com/trqsh-uz/trqsh/internal/entitlerpc"
	"github.com/trqsh-uz/trqsh/pkg/authz"
	"github.com/trqsh-uz/trqsh/pkg/proto"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	cfg := api.DefaultConfig()
	cfg.DevAuth = true
	srv, err := api.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	ts := httptest.NewServer(srv.Router())
	t.Cleanup(ts.Close)
	return ts
}

func postJSON(t *testing.T, url, bearer string, body any, out any) *http.Response {
	t.Helper()
	buf, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	if out != nil {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("decode %s: %v (body: %s)", url, err, b)
		}
	}
	return resp
}

// signupAndKey creates an account and returns (accessToken, apiKey).
func signupAndKey(t *testing.T, ts *httptest.Server, email string) (string, string) {
	t.Helper()
	var signup struct {
		Tokens struct {
			Access string `json:"access_token"`
		} `json:"tokens"`
	}
	postJSON(t, ts.URL+"/v1/auth/signup", "", map[string]string{"email": email, "name": "Test"}, &signup)
	if signup.Tokens.Access == "" {
		t.Fatal("no access token from signup")
	}
	var key struct {
		APIKey string `json:"api_key"`
	}
	resp := postJSON(t, ts.URL+"/v1/api-keys", signup.Tokens.Access, map[string]string{"name": "cli"}, &key)
	if resp.StatusCode != http.StatusCreated || !strings.HasPrefix(key.APIKey, "tq_live_") {
		t.Fatalf("create api-key failed: status %d key %q", resp.StatusCode, key.APIKey)
	}
	return signup.Tokens.Access, key.APIKey
}

func TestSignupAndAPIKeyLifecycle(t *testing.T) {
	ts := testServer(t)
	access, apiKey := signupAndKey(t, ts, "a@example.com")

	// List keys shows the created key (without plaintext).
	req, _ := http.NewRequest("GET", ts.URL+"/v1/api-keys", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	resp, _ := http.DefaultClient.Do(req)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), "tq_live_") || strings.Contains(string(body), apiKey) {
		t.Fatalf("list should show prefix but not the full key: %s", body)
	}

	// Unauthenticated request is rejected.
	r2, _ := http.Get(ts.URL + "/v1/api-keys")
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", r2.StatusCode)
	}
	_ = r2.Body.Close()
}

// sellPlans makes the servers a test starts charge for plans, as in production.
// Without a payment provider every org gets Pro.
func sellPlans(t *testing.T) {
	t.Helper()
	t.Setenv("TRQSH_BILLING_PROVIDER", "polar")
	t.Setenv("TRQSH_POLAR_ACCESS_TOKEN", "test-token")
}

// A self-hosted deployment has nowhere to buy a plan, so sign-up must be enough.
func TestSelfHostedOrgsGetPro(t *testing.T) {
	ts := testServer(t)
	_, apiKey := signupAndKey(t, ts, "selfhost@example.com")
	client := entitlerpc.NewClient(ts.URL, api.DefaultConfig().InternalToken)
	dec, err := client.CheckBind(context.Background(), authz.BindRequest{APIKey: apiKey, Type: "udp"})
	if err != nil || !dec.Allow || dec.Plan != "pro" {
		t.Fatalf("bind without billing = %+v (%v), want allowed on pro", dec, err)
	}
}

func TestEntitlementsOverInternalRPC(t *testing.T) {
	sellPlans(t)
	h := newAdminHarness(t)
	ts := h.ts
	_, apiKey := signupAndKey(t, ts, "b@example.com")

	// The edge's entitlements client talks to the API's internal RPC.
	client := entitlerpc.NewClient(ts.URL, api.DefaultConfig().InternalToken)
	ctx := context.Background()

	acct, plan, err := client.Authenticate(ctx, apiKey)
	if err != nil || plan != "none" || acct == "" {
		t.Fatalf("Authenticate over RPC: acct=%q plan=%q err=%v", acct, plan, err)
	}

	// A new org has no plan, so nothing opens.
	dec, err := client.CheckBind(ctx, authz.BindRequest{APIKey: apiKey, Type: "http"})
	if err != nil {
		t.Fatalf("CheckBind http: %v", err)
	}
	if dec.Allow || dec.ErrorCode != proto.CodePlanForbids || dec.ErrorMessage == "" {
		t.Fatalf("bind without a plan = %+v, want PLAN_FORBIDS with a reason", dec)
	}

	// With a plan, HTTP is allowed with an assigned subdomain.
	h.mustDo("POST", "/v1/admin/grant", map[string]any{"email": "b@example.com", "plan": "pro", "months": 1}, nil, 200)
	dec2, err := client.CheckBind(ctx, authz.BindRequest{APIKey: apiKey, Type: "http"})
	if err != nil {
		t.Fatalf("CheckBind http: %v", err)
	}
	if !dec2.Allow || dec2.AssignedSubdomain == "" {
		t.Fatalf("pro HTTP should be allowed with a subdomain, got %+v", dec2)
	}

	// A bad internal token is rejected.
	bad := entitlerpc.NewClient(ts.URL, "wrong-token")
	if _, _, err := bad.Authenticate(ctx, apiKey); err == nil {
		t.Fatal("expected internal-token rejection")
	}
}

// An edge's tunnel sync closes the history rows of tunnels it no longer serves:
// that is how tunnels orphaned by an edge restart stop showing as live.
func TestTunnelSyncClosesTunnelsTheEdgeDropped(t *testing.T) {
	ts := testServer(t)
	access, apiKey := signupAndKey(t, ts, "sync@example.com")
	client := entitlerpc.NewClient(ts.URL, api.DefaultConfig().InternalToken)
	ctx := context.Background()
	acct, _, err := client.Authenticate(ctx, apiKey)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	for _, id := range []string{"kept", "orphan"} {
		if err := client.ReportTunnel(ctx, entitlerpc.TunnelReport{
			Action: "open", EdgeID: "edge-1", SessionID: "sess-1", TunnelID: id, AccountID: acct,
			Type: "http", Host: id + ".example.test", At: time.Now().Add(-time.Hour),
		}); err != nil {
			t.Fatalf("ReportTunnel open %s: %v", id, err)
		}
	}
	if _, err := client.SyncTunnels(ctx, entitlerpc.TunnelSync{
		EdgeID: "edge-1", At: time.Now(), Live: []entitlerpc.TunnelRef{{SessionID: "sess-1", TunnelID: "kept"}},
	}); err != nil {
		t.Fatalf("SyncTunnels: %v", err)
	}

	req, _ := http.NewRequest("GET", ts.URL+"/v1/tunnels", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/tunnels: %v", err)
	}
	var live []struct {
		TunnelID string `json:"tunnel_id"`
	}
	err = json.NewDecoder(resp.Body).Decode(&live)
	_ = resp.Body.Close()
	if err != nil || len(live) != 1 || live[0].TunnelID != "kept" {
		t.Fatalf("live tunnels after sync = %+v (%v), want only \"kept\"", live, err)
	}

	bad := entitlerpc.NewClient(ts.URL, "wrong-token")
	if _, err := bad.SyncTunnels(ctx, entitlerpc.TunnelSync{EdgeID: "edge-1", At: time.Now()}); err == nil {
		t.Fatal("tunnel sync accepted a wrong internal token")
	}
}

// A plan that ends while a tunnel is open must not keep it open: the sync names
// the sessions the edge has to close.
func TestTunnelSyncEndsSessionsWithoutAPlan(t *testing.T) {
	sellPlans(t)
	h := newAdminHarness(t)
	client := entitlerpc.NewClient(h.ts.URL, api.DefaultConfig().InternalToken)
	ctx := context.Background()
	open := func(email, session string) {
		t.Helper()
		_, key := signupAndKey(t, h.ts, email)
		h.mustDo("POST", "/v1/admin/grant", map[string]any{"email": email, "plan": "pro", "months": 1}, nil, 200)
		acct, _, err := client.Authenticate(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		if err := client.ReportTunnel(ctx, entitlerpc.TunnelReport{Action: "open", EdgeID: "edge-1", SessionID: session, TunnelID: "t", AccountID: acct, Type: "http", At: time.Now().Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	open("stays@example.com", "sess-stays")
	open("ends@example.com", "sess-ends")
	sync := func() []string {
		t.Helper()
		res, err := client.SyncTunnels(ctx, entitlerpc.TunnelSync{EdgeID: "edge-1", At: time.Now(), Live: []entitlerpc.TunnelRef{{SessionID: "sess-stays", TunnelID: "t"}, {SessionID: "sess-ends", TunnelID: "t"}}})
		if err != nil {
			t.Fatal(err)
		}
		return res.EndedSessions
	}
	if ended := sync(); len(ended) != 0 {
		t.Fatalf("ended with both plans active = %v", ended)
	}
	h.mustDo("POST", "/v1/admin/revoke", map[string]any{"email": "ends@example.com"}, nil, 200)
	if ended := sync(); len(ended) != 1 || ended[0] != "sess-ends" {
		t.Fatalf("ended = %v, want [sess-ends]", ended)
	}
}

func TestReservedSubdomainLimit(t *testing.T) {
	sellPlans(t)
	ts := testServer(t)
	access, _ := signupAndKey(t, ts, "c@example.com")

	// Reserving needs a plan.
	r1 := postJSON(t, ts.URL+"/v1/subdomains", access, map[string]string{"subdomain": "first"}, nil)
	if r1.StatusCode != http.StatusForbidden {
		t.Fatalf("reserve without a plan: status %d, want 403", r1.StatusCode)
	}

	// Self-hosted (Pro) allows exactly 10.
	t.Setenv("TRQSH_BILLING_PROVIDER", "")
	t.Setenv("TRQSH_POLAR_ACCESS_TOKEN", "")
	ts = testServer(t)
	access, _ = signupAndKey(t, ts, "c@example.com")
	limit := api.PlanFor("pro").MaxReservedSubdomains
	for i := 0; i <= limit; i++ {
		want := http.StatusCreated
		if i == limit {
			want = http.StatusForbidden
		}
		if r := postJSON(t, ts.URL+"/v1/subdomains", access, map[string]string{"subdomain": fmt.Sprintf("name-%d", i)}, nil); r.StatusCode != want {
			t.Fatalf("reservation %d: status %d, want %d", i+1, r.StatusCode, want)
		}
	}
}

// A new org has none of these yet. Each must come back as [], not null: the
// dashboard reads a null body as a failed request and shows "couldn't load".
func TestEmptyListsAreArrays(t *testing.T) {
	ts := testServer(t)
	var signup struct {
		Tokens struct {
			Access string `json:"access_token"`
		} `json:"tokens"`
	}
	postJSON(t, ts.URL+"/v1/auth/signup", "", map[string]string{"email": "empty@example.com", "name": "Empty"}, &signup)
	for _, path := range []string{"/v1/subdomains", "/v1/domains", "/v1/tunnels", "/v1/api-keys"} {
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+signup.Tokens.Access)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if got := strings.TrimSpace(string(b)); resp.StatusCode != http.StatusOK || got != "[]" {
			t.Errorf("GET %s = %d %s, want 200 []", path, resp.StatusCode, got)
		}
	}
}

func TestMeWithAPIKey(t *testing.T) {
	ts := testServer(t)
	_, apiKey := signupAndKey(t, ts, "me@example.com")

	req, _ := http.NewRequest("GET", ts.URL+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/me: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/v1/me status %d: %s", resp.StatusCode, b)
	}
	var me struct {
		User struct {
			Email string `json:"email"`
		} `json:"user"`
		Plan string `json:"plan"`
		Org  struct {
			ID string `json:"id"`
		} `json:"org"`
	}
	_ = json.Unmarshal(b, &me)
	// The profile for an API-key principal resolves to the org owner.
	if me.User.Email != "me@example.com" || me.Plan != "pro" || me.Org.ID == "" {
		t.Fatalf("unexpected /v1/me for api key: %+v (%s)", me, b)
	}
}

// TestAdminGrantAndRevoke proves the approve.<base> flow: an admin logs in, grants
// a plan by email (with an expiry), the customer's key then authenticates as that
// plan, and revoke takes it away. Also checks the endpoints require auth.
func TestAdminGrantAndRevoke(t *testing.T) {
	sellPlans(t)
	cfg := api.DefaultConfig()
	cfg.DevAuth = true
	cfg.AdminUser = "root"
	cfg.AdminPassword = "s3cret-pass"
	srv, err := api.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("api.New: %v", err)
	}
	ts := httptest.NewServer(srv.Router())
	t.Cleanup(ts.Close)

	_, apiKey := signupAndKey(t, ts, "cust@example.com")

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	csrfToken := ""
	req := func(method, url string, body, out any) *http.Response {
		var r io.Reader
		if body != nil {
			buf, _ := json.Marshal(body)
			r = bytes.NewReader(buf)
		}
		rq, _ := http.NewRequest(method, url, r)
		rq.Header.Set("X-CSRF-Token", csrfToken)
		if body != nil {
			rq.Header.Set("Content-Type", "application/json")
		}
		resp, e := client.Do(rq)
		if e != nil {
			t.Fatalf("%s %s: %v", method, url, e)
		}
		if out != nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			_ = json.Unmarshal(b, out)
		}
		return resp
	}

	// Grant without a session is rejected.
	if r := req("POST", ts.URL+"/v1/admin/grant", map[string]any{"email": "cust@example.com", "plan": "pro", "months": 1}, nil); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("grant without admin session should be 401, got %d", r.StatusCode)
	}

	// Admin login sets the session cookie in the jar.
	var login struct {
		CSRF string `json:"csrf_token"`
	}
	if r := req("POST", ts.URL+"/admin/login", map[string]string{"username": "root", "password": "s3cret-pass"}, &login); r.StatusCode != http.StatusOK {
		t.Fatalf("admin login: %d", r.StatusCode)
	}
	csrfToken = login.CSRF

	// Grant Pro for a month.
	var granted struct {
		Plan string  `json:"plan"`
		Exp  *string `json:"plan_expires_at"`
	}
	if r := req("POST", ts.URL+"/v1/admin/grant", map[string]any{"email": "cust@example.com", "plan": "pro", "months": 1}, &granted); r.StatusCode != http.StatusOK {
		t.Fatalf("grant: %d", r.StatusCode)
	}
	if granted.Plan != "pro" || granted.Exp == nil {
		t.Fatalf("grant did not apply: plan=%s exp=%v", granted.Plan, granted.Exp)
	}

	// The customer's key now authenticates as Pro (UDP allowed) over the edge RPC.
	rpc := entitlerpc.NewClient(ts.URL, api.DefaultConfig().InternalToken)
	if dec, _ := rpc.CheckBind(context.Background(), authz.BindRequest{APIKey: apiKey, Type: "udp"}); !dec.Allow {
		t.Fatalf("granted pro should allow UDP: %s", dec.ErrorCode)
	}

	// Revoke → no plan (UDP denied).
	_ = req("POST", ts.URL+"/v1/admin/revoke", map[string]string{"email": "cust@example.com"}, nil).Body.Close()
	if dec, _ := rpc.CheckBind(context.Background(), authz.BindRequest{APIKey: apiKey, Type: "udp"}); dec.Allow {
		t.Fatal("revoked plan should deny UDP")
	}
}

func TestDeviceFlow(t *testing.T) {
	ts := testServer(t)
	access, _ := signupAndKey(t, ts, "d@example.com")

	// 1) CLI requests a device code.
	var code struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
	}
	postJSON(t, ts.URL+"/v1/auth/device/code", "", nil, &code)
	if code.DeviceCode == "" || code.UserCode == "" {
		t.Fatal("device code missing")
	}

	// 2) Browser (authed) approves the user code.
	rApprove := postJSON(t, ts.URL+"/v1/auth/device/approve", access, map[string]string{"user_code": code.UserCode}, nil)
	if rApprove.StatusCode != http.StatusOK {
		t.Fatalf("approve: status %d", rApprove.StatusCode)
	}

	// 3) CLI polls and receives an API key.
	var tok struct {
		APIKey string `json:"api_key"`
	}
	postJSON(t, ts.URL+"/v1/auth/device/token", "", map[string]string{"device_code": code.DeviceCode}, &tok)
	if !strings.HasPrefix(tok.APIKey, "tq_live_") {
		t.Fatalf("device token did not return an api key: %q", tok.APIKey)
	}
}

func TestHandleMeIncludesProtocolLimits(t *testing.T) {
	ts := testServer(t)
	_, apiKey := signupAndKey(t, ts, "me-limits@example.com")

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v1/me: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/me status %d", resp.StatusCode)
	}
	var out struct {
		Limits struct {
			AllowTCP     bool `json:"allow_tcp"`
			AllowUDP     bool `json:"allow_udp"`
			AllowTLS     bool `json:"allow_tls"`
			RateLimitRPS int  `json:"rate_limit_rps"`
		} `json:"limits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode /v1/me: %v", err)
	}
	want := api.PlanFor("pro")
	if out.Limits.AllowTCP != want.AllowTCP ||
		out.Limits.AllowUDP != want.AllowUDP ||
		out.Limits.AllowTLS != want.AllowTLS ||
		out.Limits.RateLimitRPS != want.RateLimitRPS {
		t.Fatalf("unexpected /v1/me limits: got %+v, want tcp=%v udp=%v tls=%v rps=%v",
			out.Limits, want.AllowTCP, want.AllowUDP, want.AllowTLS, want.RateLimitRPS)
	}
}
