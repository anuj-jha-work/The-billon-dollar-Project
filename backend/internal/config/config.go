package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL               string
	Port                      string
	PublicWebURL              string
	ResendAPIKey              string
	ResendFromEmail           string
	ClerkSecretKey            string
	ClerkJWKSURL              string
	ClerkIssuer               string
	StripeWebhookSecret       string
	StripeTestWebhookSecret   string
	StripeBillingKey          string
	StripeProPriceID          string
	RazorpayWebhookSecret     string
	LemonSqueezyWebhookSecret string
}

func Load() (Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	port := getenv("PORT", "8080")
	if _, err := strconv.Atoi(port); err != nil {
		return Config{}, fmt.Errorf("PORT must be a numeric port")
	}

	return Config{
		DatabaseURL:               databaseURL,
		Port:                      port,
		PublicWebURL:              getenv("PUBLIC_WEB_URL", "http://localhost:3000"),
		ResendAPIKey:              getenv("RESEND_API_KEY", ""),
		ResendFromEmail:           getenv("RESEND_FROM_EMAIL", ""),
		ClerkSecretKey:            getenv("CLERK_SECRET_KEY", ""),
		ClerkJWKSURL:              getenv("CLERK_JWKS_URL", ""),
		ClerkIssuer:               getenv("CLERK_ISSUER", ""),
		StripeWebhookSecret:       getenv("STRIPE_WEBHOOK_SECRET", ""),
		StripeTestWebhookSecret:   getenv("STRIPE_TEST_WEBHOOK_SECRET", ""),
		StripeBillingKey:          getenv("STRIPE_API_KEY", ""),
		StripeProPriceID:          getenv("STRIPE_PRO_PRICE_ID", ""),
		RazorpayWebhookSecret:     getenv("RAZORPAY_WEBHOOK_SECRET", ""),
		LemonSqueezyWebhookSecret: getenv("LEMONSQUEEZY_WEBHOOK_SECRET", ""),
	}, nil
}

func getenv(name, fallback string) string {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	return value
}
