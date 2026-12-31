package api_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/trqsh-uz/trqsh/internal/billing"
)

// TestPlansPublicUnauthenticatedAndOrdered proves the endpoint the marketing
// site's build-time genplans.mjs depends on: no auth required, and plans come
// back in display order (pro, team, payg) rather than Go's randomized
// map order, since the site renders them in that sequence without re-sorting.
func TestPlansPublicUnauthenticatedAndOrdered(t *testing.T) {
	ts := testServer(t)

	resp, err := http.Get(ts.URL + "/v1/plans/public")
	if err != nil {
		t.Fatalf("GET /v1/plans/public: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (no auth header sent)", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	var plans []map[string]any
	if err := json.Unmarshal(body, &plans); err != nil {
		t.Fatalf("decode: %v (body: %s)", err, body)
	}
	if len(plans) != 3 {
		t.Fatalf("got %d plans, want 3", len(plans))
	}

	wantOrder := []string{"pro", "team", "payg"}
	for i, code := range wantOrder {
		if got := plans[i]["code"]; got != code {
			t.Errorf("plans[%d].code = %v, want %q", i, got, code)
		}
	}

	for _, p := range plans {
		if _, present := p["stripe_prices"]; present {
			t.Errorf("plan %v: stripe_prices must not appear in the public catalog", p["code"])
		}
	}
}

// The site shows a committed copy of the catalog. Compare it with this
// revision, not the deployed API: a price change has to update both at once.
func TestSitePlanCatalogMatchesSource(t *testing.T) {
	src, err := os.ReadFile("../../web/site/lib/catalog.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, list, ok := strings.Cut(string(src), "export const CATALOG: CatalogPlan[] = ")
	if !ok {
		t.Fatal("catalog.generated.ts has no CATALOG export")
	}
	var site, source []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimSpace(list), ";")), &site); err != nil {
		t.Fatalf("parse catalog.generated.ts: %v", err)
	}

	resp, err := http.Get(testServer(t).URL + "/v1/plans/public")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(&source); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(site, source) {
		t.Errorf("web/site/lib/catalog.generated.ts is stale; run genplans.mjs with TRQSH_API_URL set to an API built from this revision\nsite:   %v\nsource: %v", site, source)
	}
}

// The site advertises the trial that checkout actually gives.
func TestSiteTrialMatchesCheckout(t *testing.T) {
	src, err := os.ReadFile("../../web/site/lib/site.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("export const TRIAL_DAYS = %d;", billing.DefaultConfig().TrialDays); !strings.Contains(string(src), want) {
		t.Errorf("web/site/lib/site.ts should contain %q", want)
	}
}
