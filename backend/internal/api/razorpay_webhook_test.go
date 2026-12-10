package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"invoice-chaser/internal/config"
)

func TestRazorpayWebhook(t *testing.T) {
	const secret = "test-webhook-secret"
	cases := []struct {
		name    string
		body    string
		eventID string
		secret  string
		signed  bool
		want    int
	}{
		{"unconfigured", `{}`, "", "", false, http.StatusServiceUnavailable},
		{"invalid signature", `{}`, "", secret, false, http.StatusUnauthorized},
		{"malformed body", `{`, "", secret, true, http.StatusBadRequest},
		{"partial invoice", `{"event":"invoice.partially_paid"}`, "evt1", secret, true, http.StatusOK},
		{"partial link", `{"event":"payment_link.partially_paid"}`, "evt2", secret, true, http.StatusOK},
		{"missing event ID", `{"event":"invoice.paid","payload":{"invoice":{"entity":{"id":"inv_abc"}}}}`, "", secret, true, http.StatusBadRequest},
		{"missing payment link", `{"event":"payment_link.paid","payload":{}}`, "evt3", secret, true, http.StatusBadRequest},
		{"mismatched reference", `{"event":"invoice.paid","payload":{"invoice":{"entity":{"id":"plink_abc"}}}}`, "evt4", secret, true, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewRouter(config.Config{RazorpayWebhookSecret: tc.secret}, nil, nil)
			request := httptest.NewRequest(http.MethodPost, "/webhooks/razorpay", strings.NewReader(tc.body))
			if tc.signed {
				mac := hmac.New(sha256.New, []byte(secret))
				mac.Write([]byte(tc.body))
				request.Header.Set("X-Razorpay-Signature", hex.EncodeToString(mac.Sum(nil)))
			}
			request.Header.Set("X-Razorpay-Event-Id", tc.eventID)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.want, response.Body.String())
			}
			if tc.want == http.StatusOK && !strings.Contains(response.Body.String(), `"status":"ignored"`) {
				t.Fatalf("expected ignored event, got %s", response.Body.String())
			}
		})
	}
}
