package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	"invoice-chaser/internal/billing"
	"invoice-chaser/internal/migrations"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestStripeInvoiceAndSubscriptionPostgres(t *testing.T) {
	server, ctx, workspace := newStripeFlowServer(t)
	invoice := map[string]any{
		"id": "in_invoice01", "number": "STRIPE-001", "customer_name": "Example",
		"customer_email": "client@example.test", "collection_method": "send_invoice", "status": "open",
		"amount_due": 12550, "currency": "inr", "due_date": time.Now().Add(7 * 24 * time.Hour).Unix(),
		"hosted_invoice_url": "https://invoice.stripe.com/test", "metadata": map[string]string{stripeInvoiceWorkspaceKey: workspace},
	}
	post := func(eventID, eventType string, object any, want int) {
		t.Helper()
		payload, err := json.Marshal(map[string]any{"id": eventID, "type": eventType, "data": map[string]any{"object": object}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
		now := time.Now().Unix()
		req.Header.Set("Stripe-Signature", "t="+strconv.FormatInt(now, 10)+",v1="+stripeTestSignature(payload, server.stripeSecret, now))
		response := httptest.NewRecorder()
		server.stripeWebhook(response, req)
		if response.Code != want {
			t.Fatalf("%s = %d, want %d: %s", eventType, response.Code, want, response.Body.String())
		}
	}
	assertState := func(id, expectedStatus string, expectedQueued int) {
		t.Helper()
		var status string
		var queued int
		err := server.db.QueryRow(ctx, `
SELECT status, (SELECT COUNT(*) FROM reminder_logs WHERE invoice_id=invoices.id AND status='QUEUED')
FROM invoices WHERE user_id=$1 AND external_invoice_id=$2`, workspace, id).Scan(&status, &queued)
		if err != nil || status != expectedStatus || queued != expectedQueued {
			t.Fatalf("%s status=%s reminders=%d err=%v", id, status, queued, err)
		}
	}
	post("evt_finalized1", "invoice.finalized", invoice, http.StatusOK)
	post("evt_finalized1", "invoice.finalized", invoice, http.StatusOK)
	assertState("in_invoice01", "PENDING", 4)
	post("evt_paid1", "invoice.paid", invoice, http.StatusOK)
	post("evt_paid1", "invoice.paid", invoice, http.StatusOK)
	assertState("in_invoice01", "PAID", 0)
	invoice["id"], invoice["number"] = "in_invoice02", "STRIPE-002"
	post("evt_paid2", "invoice.paid", invoice, http.StatusOK)
	post("evt_finalized2", "invoice.finalized", invoice, http.StatusOK)
	assertState("in_invoice02", "PAID", 0)
	invoice["id"], invoice["number"], invoice["collection_method"] = "in_saas01", "STRIPE-003", "charge_automatically"
	post("evt_saas1", "invoice.finalized", invoice, http.StatusOK)
	var count int
	if err := server.db.QueryRow(ctx, "SELECT COUNT(*) FROM invoices WHERE user_id=$1", workspace).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected two imported invoices, got %d (%v)", count, err)
	}

	provider := server.stripeBilling.(*stripeFlowProvider)
	link, err := server.openStripeCheckout(ctx, workspace)
	if err != nil || link != provider.checkout.URL {
		t.Fatalf("checkout link=%q err=%v", link, err)
	}
	link, err = server.openStripeCheckout(ctx, workspace)
	if err != nil || link != provider.checkout.URL || provider.attempts != 1 {
		t.Fatalf("checkout retry link=%q attempts=%d err=%v", link, provider.attempts, err)
	}
	portal := httptest.NewRecorder()
	portalRequest := httptest.NewRequest(http.MethodPost, "/api/billing/portal", nil).
		WithContext(context.WithValue(ctx, userIDContextKey, workspace))
	server.stripePortal(portal, portalRequest)
	if portal.Code != http.StatusOK || !bytes.Contains(portal.Body.Bytes(), []byte("https://billing.stripe.com/")) {
		t.Fatalf("billing portal response=%d %s", portal.Code, portal.Body.String())
	}
	provider.subscription.ID, provider.subscription.Customer, provider.subscription.Status = "sub_sample", "cus_sample", "active"
	provider.subscription.Metadata = map[string]string{billing.StripeBillingWorkspaceKey: workspace}
	if err := json.Unmarshal([]byte(`{"data":[{"price":{"id":"price_sample"}}]}`), &provider.subscription.Items); err != nil {
		t.Fatal(err)
	}
	assertPlan := func(expected string, expired bool) {
		t.Helper()
		var plan string
		var trialExpired bool
		err := server.db.QueryRow(ctx, "SELECT plan, trial_ends_at <= NOW() FROM users WHERE id=$1", workspace).Scan(&plan, &trialExpired)
		if err != nil || plan != expected || trialExpired != expired {
			t.Fatalf("plan=%s expired=%v err=%v", plan, trialExpired, err)
		}
	}
	foreign := provider.subscription
	foreign.Customer = "cus_other"
	post("evt_unrelated", "customer.subscription.created", foreign, http.StatusOK)
	assertPlan("TRIAL", false)
	post("evt_newsub", "customer.subscription.created", provider.subscription, http.StatusOK)
	post("evt_newsub", "customer.subscription.created", provider.subscription, http.StatusOK)
	assertPlan("PRO_MONTHLY", false)
	oldSnapshot := provider.subscription
	provider.subscription.Status = "canceled"
	post("evt_cancel", "customer.subscription.deleted", provider.subscription, http.StatusOK)
	post("evt_oldactive", "customer.subscription.updated", oldSnapshot, http.StatusOK)
	assertPlan("TRIAL", true)
}

type stripeFlowProvider struct {
	checkout     billing.StripeCheckoutSession
	subscription billing.StripeSubscription
	attempts     int
}

func (*stripeFlowProvider) CreateCustomer(context.Context, string) (string, error) {
	return "cus_sample", nil
}

func (p *stripeFlowProvider) CreateCheckout(context.Context, string, string, string, string, string) (billing.StripeCheckoutSession, error) {
	p.attempts++
	return p.checkout, nil
}

func (p *stripeFlowProvider) Checkout(context.Context, string) (billing.StripeCheckoutSession, error) {
	return p.checkout, nil
}

func (p *stripeFlowProvider) Subscription(context.Context, string) (billing.StripeSubscription, error) {
	return p.subscription, nil
}

func (*stripeFlowProvider) CreatePortal(context.Context, string, string) (string, error) {
	return "https://billing.stripe.com/p/session/test", nil
}

func newStripeFlowServer(t *testing.T) (*Server, context.Context, string) {
	t.Helper()
	db := os.Getenv("REMINDER_TEST_DATABASE_URL")
	if db == "" {
		t.Skip("set REMINDER_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	config, err := pgxpool.ParseConfig(db)
	if err != nil {
		t.Fatal("invalid REMINDER_TEST_DATABASE_URL")
	}
	if production := os.Getenv("DATABASE_URL"); production != "" {
		live, err := pgxpool.ParseConfig(production)
		if err != nil || (config.ConnConfig.Host == live.ConnConfig.Host &&
			config.ConnConfig.Port == live.ConnConfig.Port && config.ConnConfig.Database == live.ConnConfig.Database) {
			t.Fatal("select a test database separate from DATABASE_URL")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("stripe_test_%x", rand.Text())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	testURL, err := url.Parse(db)
	if err != nil || (testURL.Scheme != "postgres" && testURL.Scheme != "postgresql") {
		t.Fatal("REMINDER_TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	query := testURL.Query()
	query.Set("search_path", schema)
	testURL.RawQuery = query.Encode()
	if err := migrations.Apply(ctx, testURL.String(), "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(ctx, testURL.String(), "../../../migrations"); err != nil {
		t.Fatalf("migration replay: %v", err)
	}
	var userID string
	if err := pool.QueryRow(ctx, `
INSERT INTO users(auth_provider_id,email,reply_to_email) VALUES ('stripe-flow','owner@example.test','owner@example.test')
RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	provider := &stripeFlowProvider{checkout: billing.StripeCheckoutSession{ID: "cs_test_sample", Status: "open", URL: "https://checkout.stripe.com/test"}}
	server := &Server{db: pool, allowedOrigin: "https://example.test", stripeSecret: "stripe-flow-test", stripeProPrice: "price_sample", stripeBilling: provider}
	return server, ctx, userID
}
