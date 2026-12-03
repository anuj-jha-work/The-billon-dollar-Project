package api

import "net/http"

func (s *Server) dashboardSummary(w http.ResponseWriter, r *http.Request) {
	var summary struct {
		OutstandingCents     int64 `json:"outstanding_cents"`
		OverdueCents         int64 `json:"overdue_cents"`
		RecoveredMonthCents  int64 `json:"recovered_month_cents"`
		QueuedRemindersCount int64 `json:"queued_reminders_count"`
	}
	err := s.db.QueryRow(r.Context(), `
SELECT
    COALESCE(SUM(i.amount_cents) FILTER (WHERE i.status IN ('PENDING', 'OVERDUE')), 0),
    COALESCE(SUM(i.amount_cents) FILTER (WHERE i.status = 'OVERDUE'), 0),
    COALESCE((
        SELECT SUM(i.amount_cents)
        FROM invoices i
        WHERE i.user_id = $1 AND i.status = 'PAID'
          AND i.paid_at >= date_trunc('month', NOW())
          AND EXISTS (
              SELECT 1 FROM reminder_logs rl
              WHERE rl.invoice_id = i.id AND rl.status = 'SENT'
          )
    ), 0),
    (SELECT COUNT(*) FROM reminder_logs rl
        JOIN invoices i ON i.id = rl.invoice_id
        WHERE i.user_id = $1 AND rl.status = 'QUEUED')
FROM (SELECT $1::uuid AS user_id) owner
LEFT JOIN invoices i ON i.user_id = owner.user_id`, userIDFromContext(r.Context())).Scan(
		&summary.OutstandingCents,
		&summary.OverdueCents,
		&summary.RecoveredMonthCents,
		&summary.QueuedRemindersCount,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "summary_failed", "Unable to load dashboard metrics.")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}
