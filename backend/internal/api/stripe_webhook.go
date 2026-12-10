package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const stripeSignatureTolerance = 5 * time.Minute

type stripeEvent struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	LiveMode bool   `json:"livemode"`
	Data     struct {
		Object json.RawMessage `json:"object"`
	} `json:"data"`
}

func (s *Server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.stripeSecret == "" && s.stripeTestSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_not_configured", "Stripe webhook is not configured.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_webhook_body", "Unable to read webhook request.")
		return
	}
	signature := r.Header.Get("Stripe-Signature")
	now := time.Now()
	primarySignature := verifyStripeSignature(payload, signature, s.stripeSecret, now)
	testSignature := verifyStripeSignature(payload, signature, s.stripeTestSecret, now)
	if !primarySignature && !testSignature {
		writeError(w, http.StatusUnauthorized, "invalid_webhook_signature", "Stripe signature is invalid or expired.")
		return
	}

	var event stripeEvent
	if err := json.Unmarshal(payload, &event); err != nil || event.ID == "" || event.Type == "" {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Stripe event payload is invalid.")
		return
	}
	if (event.LiveMode && !primarySignature) || (!event.LiveMode && s.stripeTestSecret != "" && !testSignature) {
		writeError(w, http.StatusUnauthorized, "invalid_webhook_signature", "Stripe signature does not match this event mode.")
		return
	}
	switch event.Type {
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted",
		"customer.subscription.paused", "customer.subscription.resumed":
		if event.LiveMode {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
			return
		}
		s.stripeSubscriptionEvent(w, r, event)
		return
	}
	if event.Type != "invoice.paid" && event.Type != "invoice.finalized" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	var invoice stripeInvoice
	if err := json.Unmarshal(event.Data.Object, &invoice); err != nil || invoice.ID == "" {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Stripe invoice details are missing.")
		return
	}

	outcome, err := s.processStripeInvoice(r.Context(), event, invoice)
	if err != nil {
		if errors.Is(err, errStripeInvoiceDetails) {
			writeError(w, http.StatusBadRequest, "invalid_stripe_invoice", err.Error())
			return
		}
		if errors.Is(err, errStripeInvoiceNumberConflict) {
			writeError(w, http.StatusConflict, "duplicate_invoice", err.Error())
			return
		}
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "invoice_mapping_not_found", "No app invoice is mapped to this Stripe invoice.")
			return
		}
		writeError(w, http.StatusInternalServerError, "webhook_processing_failed", "Unable to process Stripe event.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": outcome})
}

func (s *Server) applyInvoicePaid(ctx context.Context, provider, externalID, eventID string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var invoiceID string
	if err := tx.QueryRow(ctx, `
SELECT id::text
FROM invoices
WHERE external_source = $1 AND external_invoice_id = $2
FOR UPDATE`, provider, externalID).Scan(&invoiceID); err != nil {
		return err
	}

	if err := markInvoicePaidFromEvent(ctx, tx, invoiceID, provider, eventID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func markInvoicePaidFromEvent(ctx context.Context, tx pgx.Tx, invoiceID, provider, eventID string) error {
	tag, err := tx.Exec(ctx, `
INSERT INTO billing_webhook_events (provider, event_id)
VALUES ($1, $2)
ON CONFLICT (provider, event_id) DO NOTHING`, provider, eventID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	if _, err := tx.Exec(ctx, `
UPDATE invoices
SET status = 'PAID', paid_at = COALESCE(paid_at, NOW()), updated_at = NOW()
WHERE id = $1`, invoiceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
UPDATE reminder_logs
SET status = 'CANCELLED', updated_at = NOW()
WHERE invoice_id = $1 AND status = 'QUEUED'`, invoiceID); err != nil {
		return err
	}
	return nil
}

func verifyStripeSignature(payload []byte, header, secret string, now time.Time) bool {
	if secret == "" || header == "" {
		return false
	}

	var timestamp int64
	timestampFound := false
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch key {
		case "t":
			parsed, err := strconv.ParseInt(value, 10, 64)
			if err != nil || timestampFound {
				return false
			}
			timestamp = parsed
			timestampFound = true
		case "v1":
			signatures = append(signatures, value)
		}
	}
	if !timestampFound || timestamp <= 0 || len(signatures) == 0 {
		return false
	}

	signedAt := time.Unix(timestamp, 0)
	if delta := now.Sub(signedAt); delta < -stripeSignatureTolerance || delta > stripeSignatureTolerance {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "."))
	_, _ = mac.Write(payload)
	expected := mac.Sum(nil)
	for _, signature := range signatures {
		provided, err := hex.DecodeString(signature)
		if err == nil && hmac.Equal(expected, provided) {
			return true
		}
	}
	return false
}
