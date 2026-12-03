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
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID string `json:"id"`
		} `json:"object"`
	} `json:"data"`
}

func (s *Server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.stripeSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_not_configured", "Stripe webhook is not configured.")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_webhook_body", "Unable to read webhook request.")
		return
	}
	if !verifyStripeSignature(payload, r.Header.Get("Stripe-Signature"), s.stripeSecret, time.Now()) {
		writeError(w, http.StatusUnauthorized, "invalid_webhook_signature", "Stripe signature is invalid or expired.")
		return
	}

	var event stripeEvent
	if err := json.Unmarshal(payload, &event); err != nil || event.ID == "" || event.Type == "" {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Stripe event payload is invalid.")
		return
	}
	if event.Type != "invoice.paid" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}
	if event.Data.Object.ID == "" {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Stripe invoice ID is missing.")
		return
	}

	if err := s.applyStripeInvoicePaid(r.Context(), event); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "invoice_mapping_not_found", "No app invoice is mapped to this Stripe invoice.")
			return
		}
		writeError(w, http.StatusInternalServerError, "webhook_processing_failed", "Unable to process Stripe event.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "processed"})
}

func (s *Server) applyStripeInvoicePaid(ctx context.Context, event stripeEvent) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var invoiceID string
	if err := tx.QueryRow(ctx, `
SELECT id::text
FROM invoices
WHERE external_source = 'STRIPE' AND external_invoice_id = $1
FOR UPDATE`, event.Data.Object.ID).Scan(&invoiceID); err != nil {
		return err
	}

	tag, err := tx.Exec(ctx, `
INSERT INTO billing_webhook_events (provider, event_id)
VALUES ('STRIPE', $1)
ON CONFLICT (provider, event_id) DO NOTHING`, event.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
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
	return tx.Commit(ctx)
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
