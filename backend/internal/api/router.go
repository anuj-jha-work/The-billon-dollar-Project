package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"invoice-chaser/internal/billing"
	"invoice-chaser/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

var brandColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type ReminderStore interface {
	MarkPaid(ctx context.Context, invoiceID string) error
	ScheduleInvoice(ctx context.Context, invoiceID string) (int, error)
}

type Server struct {
	db               *pgxpool.Pool
	reminders        ReminderStore
	verifier         *clerkVerifier
	clerkSecretKey   string
	clerkClient      *http.Client
	allowedOrigin    string
	stripeSecret     string
	stripeTestSecret string
	stripeBilling    stripeBillingClient
	stripeProPrice   string
	razorpaySecret   string
}

func NewRouter(cfg config.Config, db *pgxpool.Pool, reminders ReminderStore) http.Handler {
	server := &Server{
		db:               db,
		reminders:        reminders,
		clerkSecretKey:   cfg.ClerkSecretKey,
		clerkClient:      &http.Client{Timeout: 8 * time.Second},
		allowedOrigin:    strings.TrimRight(cfg.PublicWebURL, "/"),
		stripeSecret:     cfg.StripeWebhookSecret,
		stripeTestSecret: cfg.StripeTestWebhookSecret,
		razorpaySecret:   cfg.RazorpayWebhookSecret,
	}
	if cfg.ClerkJWKSURL != "" {
		server.verifier = newClerkVerifier(cfg.ClerkJWKSURL, cfg.ClerkIssuer)
	}
	// The public practice deployment can create sandbox Checkout sessions only.
	testKey := strings.HasPrefix(cfg.StripeBillingKey, "sk_test_") || strings.HasPrefix(cfg.StripeBillingKey, "rk_test_")
	if testKey && strings.HasPrefix(cfg.StripeProPriceID, "price_") && (cfg.StripeWebhookSecret != "" || cfg.StripeTestWebhookSecret != "") {
		server.stripeBilling = billing.NewStripeClient(cfg.StripeBillingKey)
		server.stripeProPrice = cfg.StripeProPriceID
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", server.health)
	mux.HandleFunc("POST /webhooks/stripe", server.stripeWebhook)
	mux.HandleFunc("POST /webhooks/razorpay", server.razorpayWebhook)
	mux.Handle("GET /api/dashboard/summary", server.requireUser(http.HandlerFunc(server.dashboardSummary)))
	mux.Handle("GET /api/invoices", server.requireUser(http.HandlerFunc(server.listInvoices)))
	mux.Handle("POST /api/invoices", server.requireUser(http.HandlerFunc(server.createInvoice)))
	mux.Handle("POST /api/invoices/import-csv", server.requireUser(http.HandlerFunc(server.importCSV)))
	mux.Handle("PATCH /api/invoices/{id}/status", server.requireUser(http.HandlerFunc(server.updateInvoiceStatus)))
	mux.Handle("GET /api/rules", server.requireUser(http.HandlerFunc(server.getRules)))
	mux.Handle("PUT /api/rules", server.requireUser(http.HandlerFunc(server.updateRules)))
	mux.Handle("GET /api/settings", server.requireUser(http.HandlerFunc(server.getSettings)))
	mux.Handle("PUT /api/settings", server.requireUser(http.HandlerFunc(server.updateSettings)))
	mux.Handle("POST /api/billing/checkout", server.requireUser(http.HandlerFunc(server.stripeCheckout)))
	mux.Handle("POST /api/billing/portal", server.requireUser(http.HandlerFunc(server.stripePortal)))

	return server.cors(mux)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && origin == s.allowedOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && origin != s.allowedOrigin {
				writeError(w, http.StatusForbidden, "origin_not_allowed", "This origin is not allowed.")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		return
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
}
