package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"

	"invoice-chaser/internal/billing"

	"github.com/jackc/pgx/v5"
)

var errStripeCheckoutUnavailable = errors.New("checkout is unavailable for this workspace; check your plan or open the billing portal")

type stripeBillingClient interface {
	CreateCustomer(context.Context, string) (string, error)
	CreateCheckout(context.Context, string, string, string, string, string) (billing.StripeCheckoutSession, error)
	Checkout(context.Context, string) (billing.StripeCheckoutSession, error)
	Subscription(context.Context, string) (billing.StripeSubscription, error)
	CreatePortal(context.Context, string, string) (string, error)
}

func (s *Server) stripeCheckout(w http.ResponseWriter, r *http.Request) {
	if s.stripeBilling == nil || s.allowedOrigin == "" {
		writeError(w, http.StatusServiceUnavailable, "billing_not_configured", "Stripe test billing is not configured.")
		return
	}
	link, err := s.openStripeCheckout(r.Context(), userIDFromContext(r.Context()))
	if errors.Is(err, errStripeCheckoutUnavailable) {
		writeError(w, http.StatusConflict, "checkout_unavailable", err.Error())
		return
	}
	if err != nil || !stripeHostedURL(link, "checkout.stripe.com") {
		log.Printf("open Stripe checkout: %v", err)
		writeError(w, http.StatusBadGateway, "checkout_failed", "Unable to open Stripe Checkout.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

func (s *Server) openStripeCheckout(ctx context.Context, userID string) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var customer, status, session, attempt, plan string
	if err := tx.QueryRow(ctx, `
SELECT COALESCE(stripe_billing_customer_id, ''), COALESCE(stripe_subscription_status, ''),
       COALESCE(stripe_checkout_session_id, ''), COALESCE(stripe_checkout_attempt::text, ''), plan::text
FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&customer, &status, &session, &attempt, &plan); err != nil {
		return "", err
	}
	if plan != "TRIAL" || (status != "" && !terminalStripeSubscription(status)) {
		return "", errStripeCheckoutUnavailable
	}
	if customer == "" {
		customer, err = s.stripeBilling.CreateCustomer(ctx, userID)
		if err != nil || !strings.HasPrefix(customer, "cus_") {
			return "", errors.New("could not create a Stripe customer")
		}
		if _, err := tx.Exec(ctx, "UPDATE users SET stripe_billing_customer_id=$2 WHERE id=$1", userID, customer); err != nil {
			return "", err
		}
	}
	if session != "" {
		existing, err := s.stripeBilling.Checkout(ctx, session)
		if err != nil {
			return "", err
		}
		switch existing.Status {
		case "open":
			return existing.URL, nil
		case "expired":
			attempt = ""
		default:
			return "", errStripeCheckoutUnavailable
		}
	}
	if attempt == "" {
		if err := tx.QueryRow(ctx, `
UPDATE users SET stripe_checkout_attempt=gen_random_uuid(), stripe_checkout_session_id=NULL
WHERE id=$1 RETURNING stripe_checkout_attempt::text`, userID).Scan(&attempt); err != nil {
			return "", err
		}
	}
	// Persist the attempt before the external call so a retry uses the same idempotency key.
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	checkout, err := s.stripeBilling.CreateCheckout(ctx, customer, userID, s.stripeProPrice, s.allowedOrigin+"/settings", attempt)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(checkout.ID, "cs_test_") || !stripeHostedURL(checkout.URL, "checkout.stripe.com") {
		return "", errors.New("Stripe returned an invalid sandbox Checkout session")
	}
	tag, err := s.db.Exec(ctx, `
UPDATE users SET stripe_checkout_session_id=$3 WHERE id=$1 AND stripe_checkout_attempt=$2`, userID, attempt, checkout.ID)
	if err == nil && tag.RowsAffected() == 0 {
		return "", errStripeCheckoutUnavailable
	}
	return checkout.URL, err
}

func (s *Server) stripePortal(w http.ResponseWriter, r *http.Request) {
	if s.stripeBilling == nil || s.allowedOrigin == "" {
		writeError(w, http.StatusServiceUnavailable, "billing_not_configured", "Stripe test billing is not configured.")
		return
	}
	var customer string
	if err := s.db.QueryRow(r.Context(), "SELECT COALESCE(stripe_billing_customer_id, '') FROM users WHERE id=$1",
		userIDFromContext(r.Context())).Scan(&customer); err != nil {
		writeError(w, http.StatusInternalServerError, "billing_failed", "Unable to load your billing profile.")
		return
	}
	if customer == "" {
		writeError(w, http.StatusConflict, "billing_profile_missing", "Start Checkout to create your billing profile.")
		return
	}
	link, err := s.stripeBilling.CreatePortal(r.Context(), customer, s.allowedOrigin+"/settings")
	if err != nil || !stripeHostedURL(link, "billing.stripe.com") {
		writeError(w, http.StatusBadGateway, "portal_failed", "Unable to open the Stripe billing portal.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": link})
}

func stripeHostedURL(raw, host string) bool {
	link, err := url.Parse(raw)
	return err == nil && link.Scheme == "https" && link.Host == host && link.User == nil
}

func terminalStripeSubscription(status string) bool {
	return status == "canceled" || status == "incomplete_expired"
}

func (s *Server) stripeSubscriptionEvent(w http.ResponseWriter, r *http.Request, event stripeEvent) {
	var data billing.StripeSubscription
	if err := json.Unmarshal(event.Data.Object, &data); err != nil || !strings.HasPrefix(data.ID, "sub_") {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Stripe subscription ID is missing.")
		return
	}
	userID := data.Metadata[billing.StripeBillingWorkspaceKey]
	if s.stripeBilling == nil || data.LiveMode || !workspaceIDPattern.MatchString(userID) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	if err := s.applyStripeSubscription(r.Context(), userID, event.ID, data); err != nil {
		log.Printf("apply Stripe subscription: %v", err)
		writeError(w, http.StatusInternalServerError, "webhook_processing_failed", "Unable to synchronize Stripe subscription.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "processed"})
}

func (s *Server) applyStripeSubscription(ctx context.Context, userID, eventID string, event billing.StripeSubscription) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var customer, currentSubscription, status, currentPlan string
	err = tx.QueryRow(ctx, `
SELECT COALESCE(stripe_billing_customer_id,''), COALESCE(subscription_id,''),
       COALESCE(stripe_subscription_status,''), plan::text
FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(&customer, &currentSubscription, &status, &currentPlan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if customer == "" || customer != event.Customer || currentPlan == "LIFETIME" ||
		(currentSubscription != "" && currentSubscription != event.ID && !terminalStripeSubscription(status)) {
		return nil
	}

	tag, err := tx.Exec(ctx, `
INSERT INTO billing_webhook_events (provider,event_id) VALUES ('STRIPE',$1)
ON CONFLICT (provider,event_id) DO NOTHING`, eventID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	// Stripe can deliver events out of order. Serialize updates and fetch the current subscription state.
	subscription, err := s.stripeBilling.Subscription(ctx, event.ID)
	if err != nil {
		return err
	}
	if subscription.ID != event.ID || subscription.LiveMode || subscription.Customer != customer ||
		subscription.Metadata[billing.StripeBillingWorkspaceKey] != userID {
		return tx.Commit(ctx)
	}
	if currentSubscription != event.ID && terminalStripeSubscription(subscription.Status) {
		return tx.Commit(ctx)
	}
	plan := "TRIAL"
	if subscription.Status == "active" || subscription.Status == "trialing" {
		for _, item := range subscription.Items.Data {
			if item.Price.ID == s.stripeProPrice {
				plan = "PRO_MONTHLY"
				break
			}
		}
	}
	_, err = tx.Exec(ctx, `
UPDATE users SET subscription_id=$2, stripe_subscription_status=$3, plan=$4,
    trial_ends_at=CASE WHEN plan='PRO_MONTHLY' AND $4::plan_tier='TRIAL' THEN LEAST(trial_ends_at,NOW()) ELSE trial_ends_at END,
    stripe_checkout_attempt=CASE WHEN $5 THEN NULL ELSE stripe_checkout_attempt END,
    stripe_checkout_session_id=CASE WHEN $5 THEN NULL ELSE stripe_checkout_session_id END,
    updated_at=NOW()
WHERE id=$1`, userID, subscription.ID, subscription.Status, plan, terminalStripeSubscription(subscription.Status))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
