package mailer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type resendTestTransport struct {
	host string
}

func (transport resendTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	request = request.Clone(request.Context())
	request.URL.Scheme = "http"
	request.URL.Host = transport.host
	return http.DefaultTransport.RoundTrip(request)
}

func TestSendHTTP429IsRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/emails" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		response.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	mailer := NewResend("test-key", "reminders@example.com")
	mailer.client.Transport = resendTestTransport{host: strings.TrimPrefix(server.URL, "http://")}
	id, err := mailer.Send(context.Background(), "client@example.com", "owner@example.com", "Reminder", "Invoice is due.")
	var failure interface{ Retryable() bool }
	if id != "" || !errors.As(err, &failure) || !failure.Retryable() {
		t.Fatalf("expected retryable error and no message ID, got %q, %v", id, err)
	}
}
