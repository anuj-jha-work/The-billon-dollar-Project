package api

import (
	"net/http"
	"net/mail"
	"strings"
)

type userSettings struct {
	Email          string `json:"email"`
	BusinessName   string `json:"business_name"`
	ReplyToEmail   string `json:"reply_to_email"`
	BrandColor     string `json:"brand_color"`
	Plan           string `json:"plan"`
	WorkspaceID    string `json:"workspace_id"`
	BillingReady   bool   `json:"billing_ready"`
	BillingProfile bool   `json:"billing_profile"`
	CanCheckout    bool   `json:"can_checkout"`
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	var settings userSettings
	err := s.db.QueryRow(r.Context(), `
SELECT email, business_name, reply_to_email, brand_color, plan::text, id::text,
       stripe_billing_customer_id IS NOT NULL,
       plan = 'TRIAL' AND COALESCE(stripe_subscription_status, '') IN ('', 'canceled', 'incomplete_expired')
FROM users WHERE id = $1`, userIDFromContext(r.Context())).Scan(
		&settings.Email, &settings.BusinessName, &settings.ReplyToEmail,
		&settings.BrandColor, &settings.Plan, &settings.WorkspaceID, &settings.BillingProfile, &settings.CanCheckout,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_failed", "Unable to load profile settings.")
		return
	}
	settings.BillingReady = s.stripeBilling != nil
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var request struct {
		BusinessName string `json:"business_name"`
		ReplyToEmail string `json:"reply_to_email"`
		BrandColor   string `json:"brand_color"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Provide valid profile settings.")
		return
	}
	request.BusinessName = strings.TrimSpace(request.BusinessName)
	request.ReplyToEmail = strings.TrimSpace(request.ReplyToEmail)
	request.BrandColor = strings.TrimSpace(request.BrandColor)
	address, err := mail.ParseAddress(request.ReplyToEmail)
	if err != nil || address.Address != request.ReplyToEmail {
		writeError(w, http.StatusBadRequest, "validation_error", "Enter a valid Reply-To email.")
		return
	}
	if len(request.BusinessName) > 160 {
		writeError(w, http.StatusBadRequest, "validation_error", "Business name must be 160 characters or fewer.")
		return
	}
	if request.BrandColor == "" {
		request.BrandColor = "#0f172a"
	}
	if !brandColorPattern.MatchString(request.BrandColor) {
		writeError(w, http.StatusBadRequest, "validation_error", "Brand color must be a six-digit hex color.")
		return
	}
	_, err = s.db.Exec(r.Context(), `
UPDATE users
SET business_name = $2, reply_to_email = $3, brand_color = $4, updated_at = NOW()
WHERE id = $1`, userIDFromContext(r.Context()), request.BusinessName, request.ReplyToEmail, request.BrandColor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_update_failed", "Unable to save profile settings.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}
