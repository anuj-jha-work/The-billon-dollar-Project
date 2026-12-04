package worker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Reminder struct {
	LogID           string
	InvoiceID       string
	RuleID          string
	AttemptCount    int
	Status          string
	ClientName      string
	ClientEmail     string
	ReplyToEmail    string
	InvoiceNumber   string
	AmountCents     int64
	Currency        string
	DueDate         time.Time
	PaymentURL      string
	BusinessName    string
	SubjectTemplate string
	BodyTemplate    string
}

type Store interface {
	ClaimDue(context.Context) ([]Reminder, error)
	PrepareSend(context.Context, string) (bool, error)
	DeferForDailyBudget(context.Context, []string) error
	MarkSent(context.Context, string, string) error
	MarkFailed(context.Context, string, int, string, bool) error
	CancelReminder(context.Context, string) error
	MarkPaid(context.Context, string) error
	ScheduleInvoice(context.Context, string) (int, error)
}

var errDailyBudgetExhausted = errors.New("daily reminder sending budget exhausted")

type MailSender interface {
	Send(context.Context, string, string, string, string) (string, error)
}

type Scheduler struct {
	store  Store
	mailer MailSender
}

func NewScheduler(store Store, mailer MailSender) *Scheduler {
	return &Scheduler{store: store, mailer: mailer}
}

func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()

	reminders, err := s.store.ClaimDue(ctx)
	if err != nil {
		return 0, fmt.Errorf("claim due reminders: %w", err)
	}

	sent := 0
	for index, reminder := range reminders {
		canSend, err := s.store.PrepareSend(ctx, reminder.InvoiceID)
		if errors.Is(err, errDailyBudgetExhausted) {
			logIDs := make([]string, 0, len(reminders)-index)
			for _, deferred := range reminders[index:] {
				logIDs = append(logIDs, deferred.LogID)
			}
			return sent, s.store.DeferForDailyBudget(ctx, logIDs)
		}
		if err != nil {
			if err := s.store.MarkFailed(ctx, reminder.LogID, reminder.AttemptCount, "Could not check invoice status.", true); err != nil {
				return sent, fmt.Errorf("mark overdue guard failure: %w", err)
			}
			continue
		}
		if !canSend {
			if err := s.store.CancelReminder(ctx, reminder.LogID); err != nil {
				return sent, fmt.Errorf("cancel ineligible reminder: %w", err)
			}
			continue
		}

		variables := TemplateVariables{
			ClientName:    reminder.ClientName,
			InvoiceNumber: reminder.InvoiceNumber,
			Amount:        formatAmount(reminder.AmountCents, reminder.Currency),
			DueDate:       reminder.DueDate.Format(time.DateOnly),
			PaymentURL:    reminder.PaymentURL,
			BusinessName:  reminder.BusinessName,
		}
		subject := RenderTemplate(reminder.SubjectTemplate, variables)
		body := RenderTemplate(reminder.BodyTemplate, variables)

		messageID, sendErr := s.mailer.Send(ctx, reminder.ClientEmail, reminder.ReplyToEmail, subject, body)
		if sendErr != nil {
			var responseError interface{ Retryable() bool }
			retry := errors.As(sendErr, &responseError) && responseError.Retryable()
			if err := s.store.MarkFailed(ctx, reminder.LogID, reminder.AttemptCount, sendErr.Error(), retry); err != nil {
				return sent, fmt.Errorf("mark reminder failed: %w", err)
			}
			continue
		}

		if err := s.store.MarkSent(ctx, reminder.LogID, messageID); err != nil {
			return sent, fmt.Errorf("mark reminder sent: %w", err)
		}
		sent++
	}

	return sent, nil
}

func formatAmount(amountCents int64, currency string) string {
	return fmt.Sprintf("%s %.2f", currency, float64(amountCents)/math.Pow(10, 2))
}

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) Close() {
	s.pool.Close()
}

func (s *PostgresStore) ClaimDue(ctx context.Context) ([]Reminder, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin claim transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// A previous attempt may have reached the provider before its process stopped.
	// Surface uncertain delivery for review instead of automatically sending again.
	if _, err := tx.Exec(ctx, `
UPDATE reminder_logs
SET status = 'FAILED', error_message = 'Delivery unknown after worker interruption.', updated_at = NOW()
WHERE status = 'PROCESSING' AND updated_at <= NOW() - INTERVAL '30 minutes'`); err != nil {
		return nil, fmt.Errorf("recover interrupted reminders: %w", err)
	}

	rows, err := tx.Query(ctx, `
WITH claimed AS (
    SELECT rl.id
    FROM reminder_logs rl
    JOIN invoices i ON i.id = rl.invoice_id
    JOIN users u ON u.id = i.user_id
    WHERE rl.status = 'QUEUED'
      AND rl.scheduled_for <= NOW()
      AND i.status IN ('PENDING', 'OVERDUE')
      AND (u.plan != 'TRIAL' OR u.trial_ends_at > NOW())
      AND NOT EXISTS (
          SELECT 1 FROM reminder_daily_budget
          WHERE utc_day = (statement_timestamp() AT TIME ZONE 'UTC')::date AND attempts >= 90
      )
    ORDER BY rl.scheduled_for ASC
    LIMIT 50
    FOR UPDATE OF rl SKIP LOCKED
),
updated AS (
    UPDATE reminder_logs rl
    SET status = 'PROCESSING', attempt_count = attempt_count + 1, updated_at = NOW()
    FROM claimed
    WHERE rl.id = claimed.id
    RETURNING rl.id, rl.invoice_id, rl.rule_id, rl.attempt_count
)
SELECT updated.id, updated.invoice_id, updated.rule_id, updated.attempt_count,
       i.client_name, i.client_email, u.reply_to_email, i.invoice_number,
       i.amount_cents, i.currency, i.due_date, i.payment_url,
       u.business_name, rr.subject_template, rr.body_template
FROM updated
JOIN invoices i ON i.id = updated.invoice_id
JOIN users u ON u.id = i.user_id
JOIN reminder_rules rr ON rr.id = updated.rule_id`)
	if err != nil {
		return nil, fmt.Errorf("claim and fetch due reminders: %w", err)
	}
	defer rows.Close()

	var reminders []Reminder
	for rows.Next() {
		var reminder Reminder
		if err := rows.Scan(
			&reminder.LogID, &reminder.InvoiceID, &reminder.RuleID,
			&reminder.AttemptCount, &reminder.ClientName, &reminder.ClientEmail,
			&reminder.ReplyToEmail, &reminder.InvoiceNumber, &reminder.AmountCents,
			&reminder.Currency, &reminder.DueDate, &reminder.PaymentURL,
			&reminder.BusinessName, &reminder.SubjectTemplate, &reminder.BodyTemplate,
		); err != nil {
			return nil, fmt.Errorf("scan claimed reminder: %w", err)
		}
		reminders = append(reminders, reminder)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed reminders: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit claim transaction: %w", err)
	}
	return reminders, nil
}

func (s *PostgresStore) PrepareSend(ctx context.Context, invoiceID string) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin pre-send guard: %w", err)
	}
	defer tx.Rollback(ctx)

	var status string
	if err := tx.QueryRow(ctx, "SELECT status::text FROM invoices WHERE id = $1 FOR UPDATE", invoiceID).Scan(&status); err != nil {
		return false, fmt.Errorf("load invoice status for send: %w", err)
	}
	if status != "PENDING" && status != "OVERDUE" {
		if err := tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("commit pre-send guard: %w", err)
		}
		return false, nil
	}
	if status == "PENDING" {
		if _, err := tx.Exec(ctx, `
UPDATE invoices SET status = 'OVERDUE', updated_at = NOW()
WHERE id = $1 AND due_date < CURRENT_DATE`, invoiceID); err != nil {
			return false, fmt.Errorf("flip invoice overdue: %w", err)
		}
	}
	// Count the attempt before contacting Resend. A crash can leave delivery uncertain.
	tag, err := tx.Exec(ctx, `
INSERT INTO reminder_daily_budget (utc_day, attempts)
VALUES ((clock_timestamp() AT TIME ZONE 'UTC')::date, 1)
ON CONFLICT (utc_day) DO UPDATE
SET attempts = reminder_daily_budget.attempts + 1
WHERE reminder_daily_budget.attempts < 90`)
	if err != nil {
		return false, fmt.Errorf("reserve reminder sending budget: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit pre-send guard: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, errDailyBudgetExhausted
	}
	return true, nil
}

func (s *PostgresStore) DeferForDailyBudget(ctx context.Context, logIDs []string) error {
	_, err := s.pool.Exec(ctx, `
UPDATE reminder_logs AS rl
SET status = CASE WHEN i.status IN ('PENDING', 'OVERDUE')
                  THEN 'QUEUED'::reminder_status ELSE 'CANCELLED'::reminder_status END,
    attempt_count = rl.attempt_count - 1,
    updated_at = NOW()
FROM invoices AS i
WHERE rl.invoice_id = i.id AND rl.status = 'PROCESSING' AND rl.id = ANY($1::text[]::uuid[])`, logIDs)
	if err != nil {
		return fmt.Errorf("release claims after daily budget exhaustion: %w", err)
	}
	return nil
}

func (s *PostgresStore) MarkSent(ctx context.Context, logID, messageID string) error {
	_, err := s.pool.Exec(ctx, `
UPDATE reminder_logs
SET status = 'SENT', sent_at = NOW(), provider_message_id = $2, updated_at = NOW()
WHERE id = $1 AND status = 'PROCESSING'`, logID, messageID)
	if err != nil {
		return fmt.Errorf("mark reminder sent: %w", err)
	}
	return nil
}

func (s *PostgresStore) MarkFailed(ctx context.Context, logID string, attemptCount int, errorMessage string, retry bool) error {
	status := "FAILED"
	if retry && attemptCount < 3 {
		status = "QUEUED"
	}
	_, err := s.pool.Exec(ctx, `
UPDATE reminder_logs
SET status = $2, error_message = $3, updated_at = NOW(),
    scheduled_for = CASE WHEN $2 = 'QUEUED' THEN NOW() + INTERVAL '15 minutes' ELSE scheduled_for END
WHERE id = $1 AND status = 'PROCESSING'`, logID, status, errorMessage)
	if err != nil {
		return fmt.Errorf("update reminder failure state: %w", err)
	}
	return nil
}

func (s *PostgresStore) CancelReminder(ctx context.Context, logID string) error {
	_, err := s.pool.Exec(ctx, `
UPDATE reminder_logs
SET status = 'CANCELLED', error_message = NULL, updated_at = NOW()
WHERE id = $1 AND status = 'PROCESSING'`, logID)
	if err != nil {
		return fmt.Errorf("cancel ineligible reminder: %w", err)
	}
	return nil
}

func (s *PostgresStore) MarkPaid(ctx context.Context, invoiceID string) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin paid transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `
UPDATE invoices
SET status = 'PAID', paid_at = NOW(), updated_at = NOW()
WHERE id = $1`, invoiceID); err != nil {
		return fmt.Errorf("mark invoice paid: %w", err)
	}
	if _, err := tx.Exec(ctx, `
UPDATE reminder_logs
SET status = 'CANCELLED', updated_at = NOW()
WHERE invoice_id = $1 AND status = 'QUEUED'`, invoiceID); err != nil {
		return fmt.Errorf("cancel queued reminders: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit paid transaction: %w", err)
	}
	return nil
}

func (s *PostgresStore) ScheduleInvoice(ctx context.Context, invoiceID string) (int, error) {
	commandTag, err := s.pool.Exec(ctx, `
INSERT INTO reminder_logs (invoice_id, rule_id, scheduled_for)
SELECT i.id,
       rr.id,
       GREATEST(scheduled.send_at, NOW() + INTERVAL '5 minutes')
FROM invoices i
JOIN reminder_rules rr ON rr.user_id = i.user_id
CROSS JOIN LATERAL (
    SELECT ((i.due_date + rr.offset_days)::timestamp AT TIME ZONE 'UTC')
        + rr.send_hour_utc * INTERVAL '1 hour' AS send_at
) scheduled
WHERE i.id = $1
  AND rr.is_active = TRUE
  AND scheduled.send_at > NOW() - INTERVAL '24 hours'
ON CONFLICT (invoice_id, rule_id) DO UPDATE
SET status = 'QUEUED',
    scheduled_for = EXCLUDED.scheduled_for,
    attempt_count = 0,
    error_message = NULL,
    updated_at = NOW()
WHERE reminder_logs.status = 'CANCELLED'`, invoiceID)
	if err != nil {
		return 0, fmt.Errorf("materialize invoice reminders: %w", err)
	}
	return int(commandTag.RowsAffected()), nil
}
