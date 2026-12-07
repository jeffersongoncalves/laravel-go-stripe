package stripe_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"github.com/jeffersongoncalves/laravel-go-stripe"
)

func client() *stripe.Client {
	cfg := stripe.DefaultConfig()
	cfg.Secret, cfg.APIVersion, cfg.WebhookSecret = "sk_test", "2026-11-17", "whsec"
	return stripe.WithConfig(cfg)
}

func TestFormFields(t *testing.T) {
	fields := stripe.FormFields(map[string]any{
		"customer": "cus_1",
		"items":    []map[string]any{{"price": "price_1", "quantity": 2}},
		"metadata": map[string]string{"plan": "pro"},
		"trial":    true,
		"skip":     nil,
	})
	want := url.Values{"customer": {"cus_1"}, "items[0][price]": {"price_1"}, "items[0][quantity]": {"2"}, "metadata[plan]": {"pro"}, "trial": {"true"}}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("fields = %v", fields)
	}
}

func TestCallsTheAPI(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{stripe.New()}})
	http := httpclienttest.New(app).
		Respond("*/v1/customers?*", httpclienttest.JSON(map[string]any{"data": []any{map[string]any{"id": "cus_1"}}})).
		Respond("*", httpclienttest.JSON(map[string]any{"id": "sub_1"}))
	ctx := app.Context()
	s := client()

	customer, err := s.FindCustomerByEmail(ctx, "ann@acme.com")
	if err != nil || customer["id"] != "cus_1" {
		t.Fatalf("customer = %v, %v", customer, err)
	}
	if _, err := s.CreateSubscription(ctx, "cus_1", []map[string]any{{"price": "price_1"}}, map[string]any{"metadata": map[string]any{"plan": "pro"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelSubscription(ctx, "sub_1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelSubscription(ctx, "sub_1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Invoices().Action(ctx, "in_1", "pay", nil); err != nil {
		t.Fatal(err)
	}

	sent := http.Sent()
	if sent[0].URL != "https://api.stripe.com/v1/customers?email=ann%40acme.com&limit=1" ||
		!sent[0].HasHeader("Authorization", "Bearer sk_test") || !sent[0].HasHeader("Stripe-Version", "2026-11-17") {
		t.Errorf("sent[0] = %s %v", sent[0].URL, sent[0].Header)
	}
	if body := string(sent[1].Body); body != "customer=cus_1&items%5B0%5D%5Bprice%5D=price_1&metadata%5Bplan%5D=pro" {
		t.Errorf("sent[1] = %s", body)
	}
	if body := string(sent[2].Body); body != "cancel_at_period_end=true" {
		t.Errorf("sent[2] = %s", body)
	}
	if sent[3].Method != "DELETE" || sent[3].URL != "https://api.stripe.com/v1/subscriptions/sub_1" {
		t.Errorf("sent[3] = %s %s", sent[3].Method, sent[3].URL)
	}
	if sent[4].URL != "https://api.stripe.com/v1/invoices/in_1/pay" {
		t.Errorf("sent[4] = %s", sent[4].URL)
	}
}

func TestErrors(t *testing.T) {
	app := laraveltest.New(t, laravel.Options{})
	httpclienttest.New(app).Respond("*", httpclienttest.JSON(map[string]any{
		"error": map[string]any{"type": "card_error", "code": "card_declined", "param": "source", "message": "Your card was declined."}}).WithStatus(402))
	ctx := app.Context()
	s := client()

	if _, err := s.CreateCustomer(ctx, "", nil); !errors.Is(err, stripe.ErrInvalidArgument) {
		t.Errorf("err = %v", err)
	}
	if _, err := s.CreateCheckoutSession(ctx, nil, "payment", "https://x", nil); !errors.Is(err, stripe.ErrInvalidArgument) {
		t.Errorf("err = %v", err)
	}
	_, err := s.CreatePaymentIntent(ctx, 1000, "USD", nil)
	var api *stripe.APIError
	if !errors.As(err, &api) || api.Status != 402 || api.Code != "card_declined" || api.Message != "Your card was declined." ||
		api.Body["error"].(map[string]any)["type"] != "card_error" {
		t.Errorf("err = %v", err)
	}
}

func sign(t int64, body string) string {
	mac := hmac.New(sha256.New, []byte("whsec"))
	fmt.Fprintf(mac, "%d.%s", t, body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyWebhook(t *testing.T) {
	ctx := laraveltest.New(t, laravel.Options{}).Context()
	s := client()
	body := `{"type":"invoice.paid"}`
	now := date.Now(ctx).Unix()
	check := func(payload, signature string, tolerance time.Duration, want bool) {
		t.Helper()
		if ok, err := s.VerifyWebhook(ctx, []byte(payload), signature, tolerance); err != nil || ok != want {
			t.Errorf("VerifyWebhook(%q, %q) = %v, %v", payload, signature, ok, err)
		}
	}
	good := fmt.Sprintf("t=%d,v1=deadbeef,v1=%s", now, sign(now, body))
	check(body, good, 5*time.Minute, true)
	check("tampered", good, 5*time.Minute, false)
	old := fmt.Sprintf("t=%d,v1=%s", now-600, sign(now-600, body))
	check(body, old, 5*time.Minute, false)
	check(body, old, 0, true)
	check(body, fmt.Sprintf("t=%d", now), 5*time.Minute, false)

	if _, err := stripe.WithConfig(stripe.DefaultConfig()).VerifyWebhook(ctx, nil, "", time.Minute); !errors.Is(err, stripe.ErrInvalidArgument) {
		t.Errorf("err = %v", err)
	}
}
