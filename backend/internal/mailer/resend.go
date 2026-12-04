package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"
)

type Resend struct {
	apiKey string
	from   string
	client *http.Client
}

type sendRequest struct {
	From    string   `json:"from"`
	To      []string `json:"to"`
	ReplyTo []string `json:"reply_to,omitempty"`
	Subject string   `json:"subject"`
	Html    string   `json:"html"`
}

type sendResponse struct {
	ID string `json:"id"`
}

type resendStatusError int

func (e resendStatusError) Error() string   { return fmt.Sprintf("resend returned HTTP %d", e) }
func (e resendStatusError) Retryable() bool { return int(e) == http.StatusTooManyRequests }

func NewResend(apiKey, from string) *Resend {
	return &Resend{
		apiKey: apiKey,
		from:   from,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (r *Resend) Send(ctx context.Context, to, replyTo, subject, body string) (string, error) {
	if r.apiKey == "" || r.from == "" {
		return "", fmt.Errorf("resend API key and sender address are required")
	}
	payload, err := json.Marshal(sendRequest{
		From:    r.from,
		To:      []string{to},
		ReplyTo: []string{replyTo},
		Subject: subject,
		Html:    renderHTMLBody(body),
	})
	if err != nil {
		return "", fmt.Errorf("marshal resend payload: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("create resend request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+r.apiKey)
	request.Header.Set("Content-Type", "application/json")

	response, err := r.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("send resend request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", resendStatusError(response.StatusCode)
	}

	var sent sendResponse
	if err := json.NewDecoder(response.Body).Decode(&sent); err != nil {
		return "", fmt.Errorf("decode resend response: %w", err)
	}
	if sent.ID == "" {
		return "", fmt.Errorf("resend response omitted message id")
	}
	return sent.ID, nil
}

func renderHTMLBody(body string) string {
	lines := strings.Split(html.EscapeString(body), "\n")
	return strings.Join(lines, "<br>\n")
}
