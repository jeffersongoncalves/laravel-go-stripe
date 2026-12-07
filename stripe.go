// Package stripe is a Stripe API client for Laravel for Go: customers, subscriptions, products,
// prices, Checkout sessions, billing portal, invoices, payment intents, events, and webhook
// signature verification.
package stripe

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/httpclient"
)

// Config is the client config, read from STRIPE_* env vars.
type Config struct {
	// Secret (STRIPE_SECRET) is the secret key.
	Secret string
	// Key (STRIPE_KEY) is the publishable key, for your frontend; never sent by this client.
	Key string
	// BaseURL (STRIPE_BASE_URL), default https://api.stripe.com.
	BaseURL string
	// APIVersion (STRIPE_API_VERSION) pins the API version, sent as Stripe-Version.
	APIVersion string
	// WebhookSecret (STRIPE_WEBHOOK_SECRET) is the endpoint signing secret.
	WebhookSecret string
	// DefaultLimit (STRIPE_DEFAULT_LIMIT) is the list limit, default 10.
	DefaultLimit int
}

// DefaultConfig is the config without env vars.
func DefaultConfig() Config {
	return Config{BaseURL: "https://api.stripe.com", DefaultLimit: 10}
}

// ErrInvalidArgument is returned, before sending anything, when a required argument is missing
// or no webhook secret is configured.
var ErrInvalidArgument = errors.New("stripe: invalid argument")

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrInvalidArgument, message) }

// APIError is a call Stripe refused: error.message (or error.code), error.code, the HTTP status
// and the whole body (Body["error"] has type, param, decline_code, ...).
type APIError struct {
	Status  int
	Code    string
	Message string
	Body    map[string]any
}

func (e *APIError) Error() string { return e.Message }

// Client is the package and the client.
type Client struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Client {
	c := &Client{configure: configure, config: DefaultConfig()}
	for _, f := range configure {
		f(&c.config)
	}
	return c
}

// WithConfig returns a client for cfg, without the package's env reading.
func WithConfig(cfg Config) *Client { return &Client{config: cfg} }

// Register reads STRIPE_* and installs the client.
func (c *Client) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.Secret = env.String("STRIPE_SECRET", "")
	cfg.Key = env.String("STRIPE_KEY", "")
	cfg.BaseURL = cmp.Or(env.String("STRIPE_BASE_URL", ""), cfg.BaseURL)
	cfg.APIVersion = env.String("STRIPE_API_VERSION", "")
	cfg.WebhookSecret = env.String("STRIPE_WEBHOOK_SECRET", "")
	cfg.DefaultLimit = env.Int("STRIPE_DEFAULT_LIMIT", cfg.DefaultLimit)
	for _, f := range c.configure {
		f(&cfg)
	}
	c.config = cfg
	app.Services(c)
	return nil
}

// From resolves the registered client.
func From(ctx context.Context) *Client { return laravel.ServicesOf[*Client](ctx) }

// FormFields flattens params into Stripe's bracketed form fields (items[0][price]=..,
// metadata[k]=..), like PHP's http_build_query; nils are dropped.
func FormFields(params any) url.Values {
	out := url.Values{}
	if params == nil {
		return out
	}
	// ponytail: JSON round trip normalizes structs, typed slices and maps to one shape.
	raw, err := json.Marshal(params)
	if err != nil {
		return out
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if dec.Decode(&value) != nil {
		return out
	}
	var walk func(key string, v any)
	walk = func(key string, v any) {
		switch v := v.(type) {
		case nil:
		case []any:
			for i, item := range v {
				walk(key+"["+strconv.Itoa(i)+"]", item)
			}
		case map[string]any:
			for k, item := range v {
				walk(key+"["+k+"]", item)
			}
		default:
			out.Add(key, fmt.Sprint(v))
		}
	}
	if m, ok := value.(map[string]any); ok {
		for k, v := range m {
			walk(k, v)
		}
	}
	return out
}

// merged is attributes written over required (attributes win, like PHP's array_merge).
func merged(required, attributes map[string]any) map[string]any {
	maps.Copy(required, attributes)
	return required
}

func (c *Client) send(ctx context.Context, method, path string, query, form url.Values) (map[string]any, error) {
	req := httpclient.BaseURL(strings.TrimRight(c.config.BaseURL, "/")).Token(c.config.Secret).AcceptJSON()
	if c.config.APIVersion != "" {
		req = req.Header("Stripe-Version", c.config.APIVersion)
	}
	if len(query) > 0 {
		req = req.Query(query)
	}
	if form != nil {
		req = req.Form(form)
	}
	res, err := req.Send(ctx, method, path)
	if err != nil {
		return nil, err
	}
	data, _ := res.JSON[map[string]any]()
	if res.Failed() {
		e, _ := data["error"].(map[string]any)
		code, _ := e["code"].(string)
		message, _ := e["message"].(string)
		message = cmp.Or(message, code, fmt.Sprintf("Stripe API error (HTTP %d).", res.Status))
		return nil, &APIError{Status: res.Status, Code: code, Message: message, Body: data}
	}
	return data, nil
}

// Get sends a GET with params flattened into the query string.
func (c *Client) Get(ctx context.Context, path string, params map[string]any) (map[string]any, error) {
	return c.send(ctx, http.MethodGet, path, FormFields(params), nil)
}

// Post sends body as a form, the way Stripe takes writes.
func (c *Client) Post(ctx context.Context, path string, body map[string]any) (map[string]any, error) {
	return c.send(ctx, http.MethodPost, path, nil, FormFields(body))
}

func (c *Client) Delete(ctx context.Context, path string) (map[string]any, error) {
	return c.send(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) Customers() Resource        { return Resource{c, "/v1/customers"} }
func (c *Client) Subscriptions() Resource    { return Resource{c, "/v1/subscriptions"} }
func (c *Client) Products() Resource         { return Resource{c, "/v1/products"} }
func (c *Client) Prices() Resource           { return Resource{c, "/v1/prices"} }
func (c *Client) CheckoutSessions() Resource { return Resource{c, "/v1/checkout/sessions"} }
func (c *Client) Invoices() Resource         { return Resource{c, "/v1/invoices"} }
func (c *Client) PaymentIntents() Resource   { return Resource{c, "/v1/payment_intents"} }
func (c *Client) Events() Resource           { return Resource{c, "/v1/events"} }

func (c *Client) CreateCustomer(ctx context.Context, email string, attributes map[string]any) (map[string]any, error) {
	if email == "" {
		return nil, invalid(`The "email" attribute is required.`)
	}
	return c.Customers().Create(ctx, merged(map[string]any{"email": email}, attributes))
}

// FindCustomerByEmail returns the first customer with this email, or nil.
func (c *Client) FindCustomerByEmail(ctx context.Context, email string) (map[string]any, error) {
	found, err := c.Customers().List(ctx, map[string]any{"email": email, "limit": 1})
	if err != nil {
		return nil, err
	}
	data, _ := found["data"].([]any)
	if len(data) == 0 {
		return nil, nil
	}
	customer, _ := data[0].(map[string]any)
	return customer, nil
}

// CreateSubscription takes items like []map[string]any{{"price": "price_.."}}.
func (c *Client) CreateSubscription(ctx context.Context, customerID string, items []map[string]any, attributes map[string]any) (map[string]any, error) {
	if len(items) == 0 {
		return nil, invalid("At least one item is required to create a subscription.")
	}
	return c.Subscriptions().Create(ctx, merged(map[string]any{"customer": customerID, "items": items}, attributes))
}

// CancelSubscription cancels now, or at the end of the period (cancel_at_period_end).
func (c *Client) CancelSubscription(ctx context.Context, id string, atPeriodEnd bool) (map[string]any, error) {
	if atPeriodEnd {
		return c.Subscriptions().Update(ctx, id, map[string]any{"cancel_at_period_end": true})
	}
	return c.Subscriptions().Delete(ctx, id)
}

// ResumeSubscription undoes a cancel at period end.
func (c *Client) ResumeSubscription(ctx context.Context, id string) (map[string]any, error) {
	return c.Subscriptions().Update(ctx, id, map[string]any{"cancel_at_period_end": false})
}

func (c *Client) CreateProduct(ctx context.Context, name string, attributes map[string]any) (map[string]any, error) {
	if name == "" {
		return nil, invalid(`The "name" attribute is required.`)
	}
	return c.Products().Create(ctx, merged(map[string]any{"name": name}, attributes))
}

// CreatePrice takes unitAmount in the currency's smallest unit; currency is lowercased.
func (c *Client) CreatePrice(ctx context.Context, productID string, unitAmount int64, currency string, attributes map[string]any) (map[string]any, error) {
	if productID == "" {
		return nil, invalid(`The "product" attribute is required.`)
	}
	return c.Prices().Create(ctx, merged(map[string]any{"product": productID, "unit_amount": unitAmount, "currency": strings.ToLower(currency)}, attributes))
}

// CreateCheckoutSession takes mode payment, subscription or setup.
func (c *Client) CreateCheckoutSession(ctx context.Context, lineItems []map[string]any, mode, successURL string, attributes map[string]any) (map[string]any, error) {
	if len(lineItems) == 0 {
		return nil, invalid("At least one line item is required to create a checkout session.")
	}
	return c.CheckoutSessions().Create(ctx, merged(map[string]any{"line_items": lineItems, "mode": mode, "success_url": successURL}, attributes))
}

func (c *Client) ExpireCheckoutSession(ctx context.Context, id string) (map[string]any, error) {
	return c.CheckoutSessions().Action(ctx, id, "expire", nil)
}

func (c *Client) CheckoutLineItems(ctx context.Context, id string, params map[string]any) (map[string]any, error) {
	return c.Get(ctx, "/v1/checkout/sessions/"+id+"/line_items", params)
}

// BillingPortalSession creates a customer portal session; redirect to its url.
func (c *Client) BillingPortalSession(ctx context.Context, customerID, returnURL string, attributes map[string]any) (map[string]any, error) {
	return c.Post(ctx, "/v1/billing_portal/sessions", merged(map[string]any{"customer": customerID, "return_url": returnURL}, attributes))
}

// CreatePaymentIntent takes amount in the currency's smallest unit; currency is lowercased.
func (c *Client) CreatePaymentIntent(ctx context.Context, amount int64, currency string, attributes map[string]any) (map[string]any, error) {
	return c.PaymentIntents().Create(ctx, merged(map[string]any{"amount": amount, "currency": strings.ToLower(currency)}, attributes))
}

// VerifyWebhook checks a Stripe-Signature header (t=..,v1=..[,v1=..]) against the raw body:
// HMAC-SHA256 of "t.body" with the webhook secret, constant-time compared with each v1, and t
// within tolerance of the app clock (0 = no age check).
func (c *Client) VerifyWebhook(ctx context.Context, payload []byte, signature string, tolerance time.Duration) (bool, error) {
	if c.config.WebhookSecret == "" {
		return false, invalid("No Stripe webhook secret configured. Set STRIPE_WEBHOOK_SECRET.")
	}
	var ts string
	var candidates []string
	for pair := range strings.SplitSeq(signature, ",") {
		key, value, ok := strings.Cut(pair, "=")
		switch strings.TrimSpace(key) {
		case "t":
			ts = strings.TrimSpace(value)
		case "v1":
			if ok {
				candidates = append(candidates, strings.TrimSpace(value))
			}
		}
	}
	seconds, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(candidates) == 0 {
		return false, nil
	}
	if tolerance > 0 && date.Now(ctx).Sub(time.Unix(seconds, 0)).Abs() > tolerance {
		return false, nil
	}
	mac := hmac.New(sha256.New, []byte(c.config.WebhookSecret))
	mac.Write([]byte(ts + "."))
	mac.Write(payload)
	expected := mac.Sum(nil)
	for _, candidate := range candidates {
		if got, err := hex.DecodeString(candidate); err == nil && hmac.Equal(got, expected) {
			return true, nil
		}
	}
	return false, nil
}

// Resource is one collection (/v1/customers, /v1/invoices, ...).
type Resource struct {
	client *Client
	path   string
}

// List sends limit (the configured default) unless params sets it; customer, status, type,
// starting_after, ... as Stripe takes them.
func (r Resource) List(ctx context.Context, params map[string]any) (map[string]any, error) {
	return r.client.Get(ctx, r.path, merged(map[string]any{"limit": r.client.config.DefaultLimit}, params))
}

func (r Resource) Get(ctx context.Context, id string) (map[string]any, error) {
	return r.client.Get(ctx, r.path+"/"+id, nil)
}

func (r Resource) Create(ctx context.Context, attributes map[string]any) (map[string]any, error) {
	return r.client.Post(ctx, r.path, attributes)
}

// Update posts: Stripe updates with POST.
func (r Resource) Update(ctx context.Context, id string, attributes map[string]any) (map[string]any, error) {
	return r.client.Post(ctx, r.path+"/"+id, attributes)
}

func (r Resource) Delete(ctx context.Context, id string) (map[string]any, error) {
	return r.client.Delete(ctx, r.path+"/"+id)
}

// Archive sets active=false (products, prices).
func (r Resource) Archive(ctx context.Context, id string) (map[string]any, error) {
	return r.Update(ctx, id, map[string]any{"active": false})
}

// Action posts to {path}/{id}/{action}: invoices pay/send/void, payment intents
// confirm/capture/cancel, checkout sessions expire.
func (r Resource) Action(ctx context.Context, id, action string, attributes map[string]any) (map[string]any, error) {
	return r.client.Post(ctx, r.path+"/"+id+"/"+action, attributes)
}
