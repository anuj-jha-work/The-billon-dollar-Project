package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const StripeBillingWorkspaceKey = "invoice_chaser_billing_user_id"

type StripeClient struct {
	key     string
	baseURL string
	http    *http.Client
}

type StripeCheckoutSession struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	URL    string `json:"url"`
}

type StripeSubscription struct {
	ID       string            `json:"id"`
	Customer string            `json:"customer"`
	Status   string            `json:"status"`
	LiveMode bool              `json:"livemode"`
	Metadata map[string]string `json:"metadata"`
	Items    struct {
		Data []struct {
			Price struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

func NewStripeClient(key string) *StripeClient {
	return &StripeClient{key: key, baseURL: "https://api.stripe.com/v1", http: &http.Client{Timeout: 8 * time.Second}}
}

func (c *StripeClient) CreateCustomer(ctx context.Context, userID string) (string, error) {
	var customer struct {
		ID string `json:"id"`
	}
	err := c.call(ctx, http.MethodPost, "/customers",
		url.Values{"metadata[" + StripeBillingWorkspaceKey + "]": {userID}}, "invoice-chaser-customer-"+userID, &customer)
	return customer.ID, err
}

func (c *StripeClient) CreateCheckout(ctx context.Context, customerID, userID, priceID, returnURL, attempt string) (StripeCheckoutSession, error) {
	var result StripeCheckoutSession
	err := c.call(ctx, http.MethodPost, "/checkout/sessions", url.Values{
		"mode": {"subscription"}, "customer": {customerID}, "client_reference_id": {userID},
		"line_items[0][price]": {priceID}, "line_items[0][quantity]": {"1"},
		"subscription_data[metadata][" + StripeBillingWorkspaceKey + "]": {userID},
		"success_url": {returnURL + "?billing=returned"}, "cancel_url": {returnURL},
	}, "invoice-chaser-checkout-"+attempt, &result)
	return result, err
}

func (c *StripeClient) Checkout(ctx context.Context, checkoutID string) (StripeCheckoutSession, error) {
	var result StripeCheckoutSession
	err := c.call(ctx, http.MethodGet, "/checkout/sessions/"+url.PathEscape(checkoutID), nil, "", &result)
	return result, err
}

func (c *StripeClient) Subscription(ctx context.Context, subscriptionID string) (StripeSubscription, error) {
	var result StripeSubscription
	err := c.call(ctx, http.MethodGet, "/subscriptions/"+url.PathEscape(subscriptionID), nil, "", &result)
	return result, err
}

func (c *StripeClient) CreatePortal(ctx context.Context, customerID, returnURL string) (string, error) {
	var result struct {
		URL string `json:"url"`
	}
	err := c.call(ctx, http.MethodPost, "/billing_portal/sessions",
		url.Values{"customer": {customerID}, "return_url": {returnURL}}, "", &result)
	return result.URL, err
}

func (c *StripeClient) call(ctx context.Context, method, path string, values url.Values, idempotencyKey string, result any) error {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, strings.NewReader(values.Encode()))
	if err != nil {
		return err
	}
	request.SetBasicAuth(c.key, "")
	request.Header.Set("Stripe-Version", "2026-11-18.endive")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("Stripe %s request failed: %w", method, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Stripe %s returned HTTP %d", method, response.StatusCode)
	}
	return json.NewDecoder(response.Body).Decode(result)
}
