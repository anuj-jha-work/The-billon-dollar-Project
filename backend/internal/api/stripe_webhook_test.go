package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVerifyStripeSignature(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	payload := []byte(`{"id":"evt_test","type":"invoice.paid"}`)
	secret := "whsec_test"
	timestamp := strconv.FormatInt(now.Unix(), 10)
	signature := stripeTestSignature(payload, secret, now.Unix())

	if !verifyStripeSignature(payload, "t="+timestamp+",v1="+signature, secret, now) {
		t.Fatal("expected current valid signature to pass")
	}
	if !verifyStripeSignature(payload, "t="+timestamp+",v1=invalid,v1="+signature, secret, now) {
		t.Fatal("expected a valid rotated signature to pass")
	}
	if verifyStripeSignature(payload, "t="+strconv.FormatInt(now.Add(-stripeSignatureTolerance-time.Second).Unix(), 10)+",v1="+signature, secret, now) {
		t.Fatal("expected stale signature to fail")
	}
	if verifyStripeSignature(payload, "t="+timestamp+",v1="+signature, "different_secret", now) {
		t.Fatal("expected signature signed with another secret to fail")
	}
	if verifyStripeSignature(payload, "t=0,t="+timestamp+",v1="+signature, secret, now) {
		t.Fatal("expected duplicate timestamps to fail")
	}
}

func TestStripeWebhookRequiresSecret(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", nil)
	response := httptest.NewRecorder()

	(&Server{}).stripeWebhook(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestStripeWebhookRejectsInvalidSignature(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(`{"id":"evt_test","type":"invoice.paid"}`))
	request.Header.Set("Stripe-Signature", "t="+strconv.FormatInt(time.Now().Unix(), 10)+",v1=invalid")
	response := httptest.NewRecorder()

	(&Server{stripeSecret: "whsec_test"}).stripeWebhook(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestStripeWebhookIgnoresUnhandledEvent(t *testing.T) {
	payload := []byte(`{"id":"evt_test","type":"customer.created","data":{"object":{"id":"cus_test"}}}`)
	secret := "whsec_test"
	timestamp := time.Now().Unix()
	request := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
	request.Header.Set("Stripe-Signature", "t="+strconv.FormatInt(timestamp, 10)+",v1="+stripeTestSignature(payload, secret, timestamp))
	response := httptest.NewRecorder()

	(&Server{stripeSecret: secret}).stripeWebhook(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
}

func TestStripeWebhookSeparatesLiveAndTestSecrets(t *testing.T) {
	server := &Server{stripeSecret: "live-test-fixture", stripeTestSecret: "sandbox-test-fixture"}
	for _, tc := range []struct {
		name   string
		live   bool
		secret string
		want   int
	}{
		{"live signature", true, server.stripeSecret, http.StatusOK},
		{"sandbox signature", false, server.stripeTestSecret, http.StatusOK},
		{"sandbox secret cannot sign live", true, server.stripeTestSecret, http.StatusUnauthorized},
		{"live secret cannot sign sandbox", false, server.stripeSecret, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := []byte(`{"id":"evt_test","type":"customer.created","livemode":` + strconv.FormatBool(tc.live) + `}`)
			now := time.Now().Unix()
			request := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
			request.Header.Set("Stripe-Signature", "t="+strconv.FormatInt(now, 10)+",v1="+stripeTestSignature(payload, tc.secret, now))
			response := httptest.NewRecorder()
			server.stripeWebhook(response, request)
			if response.Code != tc.want {
				t.Fatalf("status=%d want=%d: %s", response.Code, tc.want, response.Body.String())
			}
		})
	}
}

func stripeTestSignature(payload []byte, secret string, timestamp int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "."))
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}
