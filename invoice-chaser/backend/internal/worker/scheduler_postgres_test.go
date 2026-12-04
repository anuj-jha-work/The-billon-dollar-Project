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
	url := os.Getenv("REMINDER_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set REMINDER_TEST_DATABASE_URL to a disposable PostgreSQL database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid REMINDER_TEST_DATABASE_URL")
	}
	admin, err := pgxpool.NewWithConfig(ctx, config.Copy())
	if err != nil {
		t.Fatalf("open test pool: %v", err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("reminder_test_%x", rand.Text())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("open isolated pool: %v", err)
	}
	defer pool.Close()
	store := &PostgresStore{pool: pool}
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"001_initial_schema.sql", "004_reminder_daily_budget.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", file))
		if err != nil {
			t.Fatal(err)
		}
		exec(string(sql))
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
