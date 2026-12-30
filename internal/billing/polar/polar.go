// Package polar is a small, dependency-free Polar (polar.sh) client covering
// exactly the surface trqsh needs: create checkout sessions and customer-portal
// sessions, and verify and decode webhook deliveries.
//
// Like internal/billing/stripe it avoids an SDK: the parts that matter for
// correctness are small and must be unit-testable offline.
package polar

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// API hosts. Sandbox is a fully separate environment with its own access
// tokens, products, customers and webhook endpoints.
const (
	ProductionURL = "https://api.polar.sh"
	SandboxURL    = "https://sandbox-api.polar.sh"
)

// DefaultAPIVersion is the API contract this client was written against. Polar
// removes a version about six months after it becomes current and then answers
// 404, so it can be overridden without a rebuild (see WithAPIVersion).
const DefaultAPIVersion = "2026-10"

// API is the Polar surface the billing service depends on. The real Client
// implements it; tests inject a fake.
type API interface {
	CreateCheckout(ctx context.Context, p CheckoutParams) (Checkout, error)
	CreateCustomerSession(ctx context.Context, p CustomerSessionParams) (string, error)
}

// CheckoutParams creates a checkout session for one subscription product.
type CheckoutParams struct {
	ProductID          string
	ExternalCustomerID string // our org ID; Polar creates the customer on first use
	CustomerEmail      string
	CustomerName       string
	SuccessURL         string
	ReturnURL          string            // target of the checkout page's back button
	Metadata           map[string]string // copied by Polar onto the subscription
	TrialDays          int               // > 0 overrides the product's own trial
	DisableTrial       bool              // suppress any trial, including the product's
}

// CustomerSessionParams opens the customer portal. CustomerID wins when set.
type CustomerSessionParams struct {
	CustomerID         string
	ExternalCustomerID string
	ReturnURL          string
}

// Checkout is a checkout session (we only need id + redirect URL).
type Checkout struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Client is the real HTTP Polar client.
type Client struct {
	token      string
	baseURL    string
	apiVersion string
	http       *http.Client
}

var _ API = (*Client)(nil)

// New builds a client for an organization access token (polar_oat_…).
func New(token string, sandbox bool) *Client {
	base := ProductionURL
	if sandbox {
		base = SandboxURL
	}
	return &Client{
		token:      token,
		baseURL:    base,
		apiVersion: DefaultAPIVersion,
		// Polar answers these calls directly; following a redirect would only risk
		// sending the token somewhere else.
		http: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// WithBaseURL overrides the API host (used by tests to point at a stub server).
func (c *Client) WithBaseURL(u string) *Client { c.baseURL = strings.TrimRight(u, "/"); return c }

// WithAPIVersion overrides the pinned Polar-Version (blank keeps the default).
func (c *Client) WithAPIVersion(v string) *Client {
	if v != "" {
		c.apiVersion = v
	}
	return c
}

// CreateCheckout creates a hosted checkout session.
func (c *Client) CreateCheckout(ctx context.Context, p CheckoutParams) (Checkout, error) {
	body := map[string]any{"products": []string{p.ProductID}}
	setIf(body, "external_customer_id", p.ExternalCustomerID)
	setIf(body, "customer_email", p.CustomerEmail)
	setIf(body, "customer_name", p.CustomerName)
	setIf(body, "success_url", p.SuccessURL)
	setIf(body, "return_url", p.ReturnURL)
	if len(p.Metadata) > 0 {
		body["metadata"] = p.Metadata
	}
	switch {
	case p.DisableTrial:
		body["allow_trial"] = false
	case p.TrialDays > 0:
		body["trial_interval"] = "day"
		body["trial_interval_count"] = p.TrialDays
	}
	var out Checkout
	if err := c.post(ctx, "/v1/checkouts/", body, &out); err != nil {
		return Checkout{}, err
	}
	if out.URL == "" {
		return Checkout{}, errors.New("polar: checkout response has no url")
	}
	return out, nil
}

// CreateCustomerSession returns a pre-authenticated customer-portal URL.
func (c *Client) CreateCustomerSession(ctx context.Context, p CustomerSessionParams) (string, error) {
	body := map[string]any{}
	if p.CustomerID != "" {
		body["customer_id"] = p.CustomerID
	} else {
		body["external_customer_id"] = p.ExternalCustomerID
	}
	setIf(body, "return_url", p.ReturnURL)
	var out struct {
		URL string `json:"customer_portal_url"`
	}
	if err := c.post(ctx, "/v1/customer-sessions/", body, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", errors.New("polar: customer session response has no customer_portal_url")
	}
	return out.URL, nil
}

func setIf(m map[string]any, key, value string) {
	if value != "" {
		m[key] = value
	}
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Polar-Version", c.apiVersion)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &Error{Status: resp.StatusCode, Body: string(body)}
	}
	return json.Unmarshal(body, out)
}

// Error is a non-2xx Polar API response.
type Error struct {
	Status int
	Body   string
}

func (e *Error) Error() string {
	body := e.Body
	if len(body) > 512 {
		body = body[:512] + "…"
	}
	return fmt.Sprintf("polar: status %d: %s", e.Status, body)
}

// --- Webhook signature verification (Standard Webhooks) ---

// ErrInvalidSignature is returned when a webhook signature fails verification.
var ErrInvalidSignature = errors.New("polar: webhook signature verification failed")

const secretPrefix = "whsec_"

// VerifySignature checks a delivery's webhook-id, webhook-timestamp and
// webhook-signature headers against the raw request body. The signed payload is
// "id.timestamp.body", HMAC-SHA256, base64-encoded, and listed as one or more
// space-separated "v1,<signature>" entries.
func VerifySignature(payload []byte, h http.Header, secret string, tolerance time.Duration) error {
	if secret == "" {
		return errors.New("polar: empty webhook secret")
	}
	id, ts, sigs := h.Get("webhook-id"), h.Get("webhook-timestamp"), h.Get("webhook-signature")
	if id == "" || ts == "" || sigs == "" {
		return ErrInvalidSignature
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return ErrInvalidSignature
	}
	if tolerance > 0 {
		if age := time.Since(time.Unix(unix, 0)); age > tolerance || age < -tolerance {
			return errors.New("polar: webhook timestamp outside tolerance")
		}
	}
	keys := signingKeys(secret)
	for _, entry := range strings.Fields(sigs) {
		version, encoded, ok := strings.Cut(entry, ",")
		if !ok || version != "v1" {
			continue
		}
		got, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			continue
		}
		for _, key := range keys {
			if hmac.Equal(got, sign(key, id, ts, payload)) {
				return nil
			}
		}
	}
	return ErrInvalidSignature
}

// signingKeys returns the HMAC keys a secret can stand for. Secrets generated
// since 8 September 2026 follow Standard Webhooks (base64 after "whsec_"); older
// ones are used as the raw bytes of the whole string. Polar's own SDKs try both,
// because the secret itself does not say which scheme it belongs to.
func signingKeys(secret string) [][]byte {
	keys := [][]byte{[]byte(secret)}
	encoded := strings.TrimPrefix(secret, secretPrefix)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		if key, err := enc.DecodeString(encoded); err == nil && len(key) > 0 {
			return append(keys, key)
		}
	}
	return keys
}

func sign(key []byte, id, ts string, payload []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(payload)
	return mac.Sum(nil)
}

// SignHeaders produces the headers Polar sends for a payload, using the current
// (Standard Webhooks) scheme. It exists for tests and local webhook stubs.
func SignHeaders(payload []byte, secret, id string, ts time.Time) http.Header {
	keys := signingKeys(secret)
	unix := strconv.FormatInt(ts.Unix(), 10)
	h := http.Header{}
	h.Set("webhook-id", id)
	h.Set("webhook-timestamp", unix)
	h.Set("webhook-signature", "v1,"+base64.StdEncoding.EncodeToString(sign(keys[len(keys)-1], id, unix, payload)))
	return h
}

// --- Event wire types ---

// Event is the envelope of a Polar webhook payload. It carries no ID of its own;
// the webhook-id header is the stable event ID across retries and redeliveries.
type Event struct {
	Type      string          `json:"type"`
	Timestamp time.Time       `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// ParseEvent unmarshals a webhook body into an Event.
func ParseEvent(payload []byte) (Event, error) {
	var e Event
	err := json.Unmarshal(payload, &e)
	return e, err
}

// Subscription is the subset of a Polar subscription we consume.
type Subscription struct {
	ID                string         `json:"id"`
	Status            string         `json:"status"`
	ProductID         string         `json:"product_id"`
	CustomerID        string         `json:"customer_id"`
	CurrentPeriodEnd  *time.Time     `json:"current_period_end"`
	CancelAtPeriodEnd bool           `json:"cancel_at_period_end"`
	Metadata          map[string]any `json:"metadata"` // string, number or boolean values
	Customer          struct {
		ExternalID string `json:"external_id"`
	} `json:"customer"`
}

// Subscription decodes the event's data as a subscription.
func (e Event) Subscription() (Subscription, error) {
	var s Subscription
	err := json.Unmarshal(e.Data, &s)
	return s, err
}

// OrgID returns the org_id our checkout attached to the subscription ("" if the
// subscription did not come from our checkout).
func (s Subscription) OrgID() string {
	id, _ := s.Metadata["org_id"].(string)
	return id
}
