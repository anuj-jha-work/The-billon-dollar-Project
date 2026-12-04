package worker

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresDailyBudgetConcurrencyAndDeferral(t *testing.T) {
	ctx, pool, store := newPostgresTestStore(t)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
INSERT INTO users (auth_provider_id, email, reply_to_email)
VALUES ('budget-test', 'owner@example.com', 'owner@example.com');
INSERT INTO invoices (user_id, client_name, client_email, invoice_number, amount_cents, due_date, payment_url)
SELECT id, 'Client', 'client@example.com', number, 100, CURRENT_DATE - 1, 'https://example.com/pay'
FROM users CROSS JOIN (VALUES ('first'), ('second')) AS fixtures(number);
INSERT INTO reminder_rules (user_id, step, offset_days, subject_template, body_template)
SELECT id, 1, 0, 'Reminder', 'Payment due' FROM users;
INSERT INTO reminder_logs (invoice_id, rule_id, scheduled_for)
SELECT i.id, r.id, NOW() - INTERVAL '1 minute'
FROM invoices i JOIN reminder_rules r ON r.user_id = i.user_id;
INSERT INTO reminder_daily_budget VALUES ((NOW() AT TIME ZONE 'UTC')::date, 89);`)
	claims, err := store.ClaimDue(ctx)
	if err != nil || len(claims) != 2 {
		t.Fatalf("claim due: got %d claims, err=%v", len(claims), err)
	}
	type reservation struct {
		reminder Reminder
		err      error
	}
	results := make(chan reservation, len(claims))
	start := make(chan struct{})
	for _, reminder := range claims {
		go func(reminder Reminder) {
			<-start
			reserved, err := store.PrepareSend(ctx, reminder.InvoiceID)
			if err == nil && !reserved {
				err = errors.New("eligible invoice unexpectedly rejected")
			}
			results <- reservation{reminder, err}
		}(reminder)
	}
	close(start)
	var rejected Reminder
	accepted := 0
	for range claims {
		result := <-results
		switch {
		case result.err == nil:
			accepted++
			if err := store.MarkSent(ctx, result.reminder.LogID, "test-message"); err != nil {
				t.Fatal(err)
			}
		case errors.Is(result.err, errDailyBudgetExhausted):
			rejected = result.reminder
		default:
			t.Fatal(result.err)
		}
	}
	if accepted != 1 || rejected.LogID == "" {
		t.Fatalf("expected exactly one reservation, got %d", accepted)
	}
	if err := store.DeferForDailyBudget(ctx, []string{rejected.LogID}); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts, used int
	if err := pool.QueryRow(ctx, "SELECT status::text, attempt_count FROM reminder_logs WHERE id::text = $1", rejected.LogID).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT attempts FROM reminder_daily_budget").Scan(&used); err != nil {
		t.Fatal(err)
	}
	if status != "QUEUED" || attempts != 0 || used != 90 {
		t.Fatalf("got status=%s attempts=%d budget=%d, want QUEUED, 0, 90", status, attempts, used)
	}
	claims, err = store.ClaimDue(ctx)
	if err != nil || len(claims) != 0 {
		t.Fatalf("full budget should block new claims, got %d, err=%v", len(claims), err)
	}
}

func TestPostgresDuplicateClaimsStaleRecoveryAndPaidGuard(t *testing.T) {
	ctx, pool, store := newPostgresTestStore(t)
	var userID, ruleID string
	if err := pool.QueryRow(ctx, `
INSERT INTO users (auth_provider_id, email, reply_to_email)
VALUES ('claims-test', 'claims@example.com', 'claims@example.com')
RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
INSERT INTO reminder_rules (user_id, step, offset_days, subject_template, body_template)
VALUES ($1, 1, 0, 'Reminder', 'Payment due')
RETURNING id::text`, userID).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	_, firstLogID := createDueReminder(t, ctx, pool, userID, ruleID, "claim-race")

	type claimResult struct {
		reminders []Reminder
		err       error
	}
	results := make(chan claimResult, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			reminders, err := store.ClaimDue(ctx)
			results <- claimResult{reminders: reminders, err: err}
		}()
	}
	close(start)
	var claimed []Reminder
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Fatal(result.err)
		}
		claimed = append(claimed, result.reminders...)
	}
	if len(claimed) != 1 || claimed[0].LogID != firstLogID {
		t.Fatalf("concurrent claims returned %d rows, want the same single reminder only once", len(claimed))
	}

	if _, err := pool.Exec(ctx, `
UPDATE reminder_logs
SET updated_at = NOW() - INTERVAL '31 minutes'
WHERE id = $1`, firstLogID); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.ClaimDue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recovered) != 0 {
		t.Fatalf("stale claim was automatically reclaimed: %d rows", len(recovered))
	}
	var staleStatus, staleMessage string
	if err := pool.QueryRow(ctx, `
SELECT status::text, error_message FROM reminder_logs WHERE id = $1`, firstLogID).Scan(&staleStatus, &staleMessage); err != nil {
		t.Fatal(err)
	}
	if staleStatus != "FAILED" || staleMessage != "Delivery unknown after worker interruption." {
		t.Fatalf("stale reminder state = %s (%q), want FAILED for operator review", staleStatus, staleMessage)
	}

	paidInvoiceID, paidLogID := createDueReminder(t, ctx, pool, userID, ruleID, "paid-before-guard")
	mailer := &fakeMailer{}
	scheduler := NewScheduler(markPaidBeforeGuardStore{Store: store}, mailer)
	sent, err := scheduler.RunOnce(ctx)
	if err != nil || sent != 0 || mailer.attempts != 0 {
		t.Fatalf("paid invoice reached mailer: sent=%d calls=%d err=%v", sent, mailer.attempts, err)
	}
	var invoiceStatus, reminderStatus string
	if err := pool.QueryRow(ctx, "SELECT status::text FROM invoices WHERE id = $1", paidInvoiceID).Scan(&invoiceStatus); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT status::text FROM reminder_logs WHERE id = $1", paidLogID).Scan(&reminderStatus); err != nil {
		t.Fatal(err)
	}
	if invoiceStatus != "PAID" || reminderStatus != "CANCELLED" {
		t.Fatalf("payment guard left invoice=%s reminder=%s; want PAID and CANCELLED", invoiceStatus, reminderStatus)
	}
	var used int
	if err := pool.QueryRow(ctx, "SELECT COALESCE(SUM(attempts), 0) FROM reminder_daily_budget").Scan(&used); err != nil {
		t.Fatal(err)
	}
	if used != 0 {
		t.Fatalf("paid invoice consumed %d daily budget attempts, want 0", used)
	}
}

type markPaidBeforeGuardStore struct {
	Store
}

func (s markPaidBeforeGuardStore) PrepareSend(ctx context.Context, invoiceID string) (bool, error) {
	if err := s.Store.MarkPaid(ctx, invoiceID); err != nil {
		return false, err
	}
	return s.Store.PrepareSend(ctx, invoiceID)
}

func createDueReminder(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID, ruleID, invoiceNumber string) (string, string) {
	t.Helper()
	var invoiceID string
	if err := pool.QueryRow(ctx, `
INSERT INTO invoices (user_id, client_name, client_email, invoice_number, amount_cents, due_date, payment_url)
VALUES ($1, 'Client', 'client@example.com', $2, 100, CURRENT_DATE - 1, 'https://example.com/pay')
RETURNING id::text`, userID, invoiceNumber).Scan(&invoiceID); err != nil {
		t.Fatal(err)
	}
	var logID string
	if err := pool.QueryRow(ctx, `
INSERT INTO reminder_logs (invoice_id, rule_id, scheduled_for)
VALUES ($1, $2, NOW() - INTERVAL '1 minute')
RETURNING id::text`, invoiceID, ruleID).Scan(&logID); err != nil {
		t.Fatal(err)
	}
	return invoiceID, logID
}

func newPostgresTestStore(t *testing.T) (context.Context, *pgxpool.Pool, *PostgresStore) {
	t.Helper()
	url := os.Getenv("REMINDER_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set REMINDER_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid REMINDER_TEST_DATABASE_URL")
	}
	if productionURL := os.Getenv("DATABASE_URL"); productionURL != "" {
		productionConfig, err := pgxpool.ParseConfig(productionURL)
		if err != nil {
			t.Fatal("cannot verify REMINDER_TEST_DATABASE_URL is separate from DATABASE_URL")
		}
		if config.ConnConfig.Host == productionConfig.ConnConfig.Host &&
			config.ConnConfig.Port == productionConfig.ConnConfig.Port &&
			config.ConnConfig.Database == productionConfig.ConnConfig.Database {
			t.Fatal("REMINDER_TEST_DATABASE_URL must point to a different database than DATABASE_URL")
		}
	}
	admin, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatalf("open test pool: %v", err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("reminder_test_%x", rand.Text())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("open isolated pool: %v", err)
	}
	t.Cleanup(pool.Close)
	store := &PostgresStore{pool: pool}
	for _, file := range []string{"001_initial_schema.sql", "004_reminder_daily_budget.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	return ctx, pool, store
}
