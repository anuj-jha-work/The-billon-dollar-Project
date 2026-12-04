package api

import (
	"net/http"
	"strings"
)

type reminderRule struct {
	ID              string `json:"id,omitempty"`
	Step            int    `json:"step"`
	OffsetDays      int    `json:"offset_days"`
	SendHourUTC     int    `json:"send_hour_utc"`
	SubjectTemplate string `json:"subject_template"`
	BodyTemplate    string `json:"body_template"`
	IsActive        bool   `json:"is_active"`
}

func (s *Server) getRules(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `
SELECT id::text, step, offset_days, send_hour_utc, subject_template, body_template, is_active
FROM reminder_rules
WHERE user_id = $1
ORDER BY step`, userIDFromContext(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rules_failed", "Unable to load reminder rules.")
		return
	}
	defer rows.Close()
	rules := make([]reminderRule, 0, 4)
	for rows.Next() {
		var rule reminderRule
		if err := rows.Scan(&rule.ID, &rule.Step, &rule.OffsetDays, &rule.SendHourUTC, &rule.SubjectTemplate, &rule.BodyTemplate, &rule.IsActive); err != nil {
			writeError(w, http.StatusInternalServerError, "rules_failed", "Unable to read reminder rules.")
			return
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "rules_failed", "Unable to read reminder rules.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": rules})
}

func (s *Server) updateRules(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Rules []reminderRule `json:"rules"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Provide a valid reminder rules request.")
		return
	}
	if len(request.Rules) != 4 {
		writeError(w, http.StatusBadRequest, "invalid_rules", "Exactly four reminder stages are required.")
		return
	}
	seen := make(map[int]bool, 4)
	for _, rule := range request.Rules {
		if rule.Step < 1 || rule.Step > 4 || seen[rule.Step] ||
			rule.OffsetDays < -30 || rule.OffsetDays > 365 ||
			rule.SendHourUTC < 0 || rule.SendHourUTC > 23 ||
			strings.TrimSpace(rule.SubjectTemplate) == "" ||
			strings.TrimSpace(rule.BodyTemplate) == "" ||
			len(rule.SubjectTemplate) > 250 || len(rule.BodyTemplate) > 10000 {
			writeError(w, http.StatusBadRequest, "invalid_rules", "Each stage needs a unique step, valid offset, send hour, subject, and body.")
			return
		}
		seen[rule.Step] = true
	}

	ctx := r.Context()
	userID := userIDFromContext(ctx)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to update reminder rules.")
		return
	}
	defer tx.Rollback(ctx)

	for _, rule := range request.Rules {
		_, err := tx.Exec(ctx, `
INSERT INTO reminder_rules (user_id, step, offset_days, send_hour_utc, subject_template, body_template, is_active)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id, step) DO UPDATE SET
    offset_days = EXCLUDED.offset_days,
    send_hour_utc = EXCLUDED.send_hour_utc,
    subject_template = EXCLUDED.subject_template,
    body_template = EXCLUDED.body_template,
    is_active = EXCLUDED.is_active,
    updated_at = NOW()`,
			userID, rule.Step, rule.OffsetDays, rule.SendHourUTC,
			strings.TrimSpace(rule.SubjectTemplate), strings.TrimSpace(rule.BodyTemplate), rule.IsActive)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to save reminder rules.")
			return
		}
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM reminder_logs rl USING invoices i
WHERE rl.invoice_id = i.id AND i.user_id = $1 AND rl.status = 'QUEUED'`, userID); err != nil {
		writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to recalculate queued reminders.")
		return
	}
	invoiceRows, err := tx.Query(ctx, `
SELECT id::text FROM invoices WHERE user_id = $1 AND status IN ('PENDING', 'OVERDUE')`, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to reload active invoices.")
		return
	}
	invoiceIDs := make([]string, 0)
	for invoiceRows.Next() {
		var invoiceID string
		if err := invoiceRows.Scan(&invoiceID); err != nil {
			invoiceRows.Close()
			writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to reload active invoices.")
			return
		}
		invoiceIDs = append(invoiceIDs, invoiceID)
	}
	if err := invoiceRows.Err(); err != nil {
		invoiceRows.Close()
		writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to reload active invoices.")
		return
	}
	invoiceRows.Close()
	for _, invoiceID := range invoiceIDs {
		if _, err := materializeReminders(ctx, tx, invoiceID, false); err != nil {
			writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to recalculate reminder schedules.")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "rules_update_failed", "Unable to commit reminder rules.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}
