package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type razorpayEntity struct {
	Entity struct {
		ID string `json:"id"`
	} `json:"entity"`
}

type razorpayEvent struct {
	Event   string `json:"event"`
	Payload struct {
		Invoice     razorpayEntity `json:"invoice"`
		PaymentLink razorpayEntity `json:"payment_link"`
	} `json:"payload"`
}

func (s *Server) razorpayWebhook(w http.ResponseWriter, r *http.Request) {
	if s.razorpaySecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_not_configured", "Razorpay webhook is not configured.")
		return
	}

	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_webhook_body", "Unable to read webhook request.")
		return
	}
	if !verifyRazorpaySignature(payload, r.Header.Get("X-Razorpay-Signature"), s.razorpaySecret) {
		writeError(w, http.StatusUnauthorized, "invalid_webhook_signature", "Razorpay signature is invalid.")
		return
	}

	var event razorpayEvent
	if err := json.Unmarshal(payload, &event); err != nil || event.Event == "" {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Razorpay event payload is invalid.")
		return
	}

	var externalID, prefix string
	switch event.Event {
	case "invoice.paid":
		externalID, prefix = event.Payload.Invoice.Entity.ID, "inv_"
	case "payment_link.paid":
		externalID, prefix = event.Payload.PaymentLink.Entity.ID, "plink_"
	default:
		writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
		return
	}

	eventID := strings.TrimSpace(r.Header.Get("X-Razorpay-Event-Id"))
	if !validRazorpayID(externalID, prefix) || eventID == "" || len(eventID) > 255 {
		writeError(w, http.StatusBadRequest, "invalid_webhook_event", "Razorpay event ID or payment reference is invalid.")
		return
	}
	if err := s.applyInvoicePaid(r.Context(), "RAZORPAY", externalID, eventID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "invoice_mapping_not_found", "No app invoice is linked to this Razorpay reference.")
			return
		}
		writeError(w, http.StatusInternalServerError, "webhook_processing_failed", "Unable to process Razorpay event.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "processed"})
}

func validRazorpayID(id, prefix string) bool {
	suffix, found := strings.CutPrefix(id, prefix)
	if !found || suffix == "" || len(id) > 255 {
		return false
	}
	for _, character := range suffix {
		if !('a' <= character && character <= 'z') &&
			!('A' <= character && character <= 'Z') &&
			!('0' <= character && character <= '9') {
			return false
		}
	}
	return true
}

func verifyRazorpaySignature(payload []byte, signature, secret string) bool {
	provided, err := hex.DecodeString(signature)
	if err != nil || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hmac.Equal(mac.Sum(nil), provided)
}
