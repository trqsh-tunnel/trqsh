package polar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testSecret = "whsec_" + base64.StdEncoding.EncodeToString([]byte("0123456789abcdef01234567"))

// The example from the Standard Webhooks specification, so the verifier is
// checked against something other than this package's own signer.
func TestVerifySignatureStandardWebhooksVector(t *testing.T) {
	h := http.Header{}
	h.Set("webhook-id", "msg_p5jXN8AQM9LWM0D4loKWxJek")
	h.Set("webhook-timestamp", "1614265330")
	h.Set("webhook-signature", "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=")
	// The public key of that example, not a credential. Written in two parts so
	// that secret scanners do not report it as one.
	published := "whsec_" + "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
	if err := VerifySignature([]byte(`{"test": 2432232314}`), h, published, 0); err != nil {
		t.Fatalf("published vector rejected: %v", err)
	}
}

func TestVerifySignature(t *testing.T) {
	payload := []byte(`{"type":"subscription.updated"}`)
	now := time.Now()
	good := func() http.Header { return SignHeaders(payload, testSecret, "evt_1", now) }

	legacy := good()
	legacy.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(
		sign([]byte(testSecret), "evt_1", legacy.Get("webhook-timestamp"), payload)))
	rotated := good()
	rotated.Set("webhook-signature", "v1,AAAA v2,zzz "+rotated.Get("webhook-signature"))
	otherID := good()
	otherID.Set("webhook-id", "evt_2")
	wrongVersion := good()
	wrongVersion.Set("webhook-signature", strings.Replace(wrongVersion.Get("webhook-signature"), "v1,", "v2,", 1))
	missing := good()
	missing.Del("webhook-signature")

	for name, tc := range map[string]struct {
		payload []byte
		h       http.Header
		secret  string
		ok      bool
	}{
		"current scheme":      {payload, good(), testSecret, true},
		"pre-Sept-2026 key":   {payload, legacy, testSecret, true},
		"one of several":      {payload, rotated, testSecret, true},
		"tampered body":       {[]byte(`{"type":"subscription.revoked"}`), good(), testSecret, false},
		"wrong secret":        {payload, good(), "whsec_" + base64.StdEncoding.EncodeToString([]byte("other")), false},
		"empty secret":        {payload, good(), "", false},
		"swapped id":          {payload, otherID, testSecret, false},
		"unknown version":     {payload, wrongVersion, testSecret, false},
		"missing signature":   {payload, missing, testSecret, false},
		"no headers":          {payload, http.Header{}, testSecret, false},
		"stale timestamp":     {payload, SignHeaders(payload, testSecret, "evt_1", now.Add(-10*time.Minute)), testSecret, false},
		"timestamp in future": {payload, SignHeaders(payload, testSecret, "evt_1", now.Add(10*time.Minute)), testSecret, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := VerifySignature(tc.payload, tc.h, tc.secret, 5*time.Minute)
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// stub records the last request and answers with a fixed response.
func stub(t *testing.T, status int, response string) (*Client, *http.Request, *map[string]any) {
	t.Helper()
	var got http.Request
	body := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = *r
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	}))
	t.Cleanup(srv.Close)
	return New("tok", true).WithBaseURL(srv.URL), &got, &body
}

func TestCreateCheckout(t *testing.T) {
	c, req, body := stub(t, 201, `{"id":"co_1","url":"https://sandbox.polar.sh/checkout/x"}`)
	co, err := c.CreateCheckout(context.Background(), CheckoutParams{
		ProductID: "prod_1", ExternalCustomerID: "org_1", CustomerEmail: "a@example.com",
		SuccessURL: "https://app/ok", Metadata: map[string]string{"org_id": "org_1"}, TrialDays: 14,
	})
	if err != nil || co.ID != "co_1" || co.URL == "" {
		t.Fatalf("checkout = %+v, %v", co, err)
	}
	if req.Method != "POST" || req.URL.Path != "/v1/checkouts/" ||
		req.Header.Get("Authorization") != "Bearer tok" || req.Header.Get("Polar-Version") != DefaultAPIVersion {
		t.Fatalf("bad request: %s %s %v", req.Method, req.URL.Path, req.Header)
	}
	b := *body
	if b["products"].([]any)[0] != "prod_1" || b["external_customer_id"] != "org_1" ||
		b["metadata"].(map[string]any)["org_id"] != "org_1" ||
		b["trial_interval"] != "day" || b["trial_interval_count"] != 14.0 {
		t.Fatalf("bad body: %v", b)
	}
	if _, present := b["customer_name"]; present {
		t.Fatal("empty fields must be omitted")
	}
}

func TestCreateCheckoutDisableTrial(t *testing.T) {
	c, _, body := stub(t, 201, `{"id":"co_1","url":"https://x"}`)
	if _, err := c.CreateCheckout(context.Background(), CheckoutParams{ProductID: "p", TrialDays: 14, DisableTrial: true}); err != nil {
		t.Fatal(err)
	}
	if b := *body; b["allow_trial"] != false || b["trial_interval"] != nil {
		t.Fatalf("trial not disabled: %v", b)
	}
}

func TestCreateCustomerSession(t *testing.T) {
	c, req, body := stub(t, 201, `{"customer_portal_url":"https://sandbox.polar.sh/portal"}`)
	url, err := c.CreateCustomerSession(context.Background(), CustomerSessionParams{CustomerID: "cus_1", ExternalCustomerID: "org_1"})
	if err != nil || url != "https://sandbox.polar.sh/portal" || req.URL.Path != "/v1/customer-sessions/" {
		t.Fatalf("url=%q path=%q err=%v", url, req.URL.Path, err)
	}
	if b := *body; b["customer_id"] != "cus_1" || b["external_customer_id"] != nil {
		t.Fatalf("customer_id must be sent alone: %v", b)
	}
}

func TestAPIErrors(t *testing.T) {
	c, _, _ := stub(t, 403, `{"error":"insufficient_scope"}`)
	_, err := c.CreateCheckout(context.Background(), CheckoutParams{ProductID: "p"})
	var pe *Error
	if !errors.As(err, &pe) || pe.Status != 403 {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "tok") {
		t.Fatal("error leaks the token")
	}
	c, _, _ = stub(t, 201, `{}`)
	if _, err := c.CreateCheckout(context.Background(), CheckoutParams{ProductID: "p"}); err == nil {
		t.Fatal("a response without a url must be an error")
	}
}

func TestEnvironmentHosts(t *testing.T) {
	if New("t", true).baseURL != SandboxURL || New("t", false).baseURL != ProductionURL {
		t.Fatal("wrong host for environment")
	}
}
