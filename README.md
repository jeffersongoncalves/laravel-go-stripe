![Laravel Go Stripe](banners/laravel-go-stripe.png)

# Laravel Go Stripe

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-stripe?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-stripe/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-stripe/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-stripe/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-stripe?style=flat-square)](LICENSE.md)

[Stripe](https://stripe.com/docs/api) API client for [Laravel for Go](https://go.laravel.com): customers, subscriptions, products, prices, Checkout sessions, billing portal, invoices, payment intents, events, and webhook signature verification.

Go port of [jeffersongoncalves/laravel-stripe](https://github.com/jeffersongoncalves/laravel-stripe).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-stripe
```

```go
import stripe "github.com/jeffersongoncalves/laravel-go-stripe"

laravel.Options{
	Packages: []laravel.Package{stripe.New()},
}
```

| Env | Default | |
|---|---|---|
| `STRIPE_SECRET` | | Secret key, sent as the bearer token |
| `STRIPE_KEY` | | Publishable key, for your frontend (never sent) |
| `STRIPE_BASE_URL` | `https://api.stripe.com` | |
| `STRIPE_API_VERSION` | | Pinned API version, sent as `Stripe-Version` |
| `STRIPE_WEBHOOK_SECRET` | | Endpoint signing secret for `VerifyWebhook` |
| `STRIPE_DEFAULT_LIMIT` | `10` | Default `limit` for lists |

## Usage

```go
s := stripe.From(ctx)

customer, err := s.FindCustomerByEmail(ctx, "ann@acme.com") // nil when none
s.CreateCustomer(ctx, "ann@acme.com", map[string]any{"name": "Ann"})
s.CreateSubscription(ctx, "cus_1", []map[string]any{{"price": "price_1"}}, nil)
s.CancelSubscription(ctx, "sub_1", true) // at period end; false cancels now
s.ResumeSubscription(ctx, "sub_1")

product, _ := s.CreateProduct(ctx, "Pro", nil)
s.CreatePrice(ctx, "prod_1", 1999, "USD", map[string]any{"recurring": map[string]any{"interval": "month"}})
s.CreateCheckoutSession(ctx, []map[string]any{{"price": "price_1", "quantity": 1}}, "subscription", "https://acme.com/ok", nil)
s.BillingPortalSession(ctx, "cus_1", "https://acme.com/account", nil)
s.CreatePaymentIntent(ctx, 1000, "usd", nil)

// Any collection: List, Get, Create, Update, Delete, Archive, Action.
s.Invoices().List(ctx, map[string]any{"customer": "cus_1", "status": "open"})
s.Invoices().Action(ctx, "in_1", "pay", nil)
s.Products().Archive(ctx, "prod_1")
s.Events().Get(ctx, "evt_1")

// Webhooks: the raw body and the Stripe-Signature header.
ok, err := s.VerifyWebhook(ctx, body, r.Header.Get("Stripe-Signature"), 5*time.Minute)
```

Writes are sent as Stripe's bracketed form fields (`items[0][price]=..`, `metadata[k]=..`); `stripe.FormFields` shows the encoding. Errors come back as `error`: `ErrInvalidArgument` (a required argument or the webhook secret is missing, nothing sent), `*APIError` with Stripe's message, code, status and body, or the HTTP error. `stripe.WithConfig(cfg)` builds a client without the env.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
