package migrations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
)

var schema = []struct {
	file    string
	applied string
}{
	{"001_initial_schema.sql", "SELECT to_regclass('users') IS NOT NULL"},
	{"002_seed_templates.sql", "SELECT EXISTS(SELECT FROM pg_trigger WHERE tgrelid=to_regclass('users') AND tgname='trg_seed_default_reminder_rules')"},
	{"003_stripe_webhooks.sql", "SELECT to_regclass('billing_webhook_events') IS NOT NULL"},
	{"004_reminder_daily_budget.sql", "SELECT to_regclass('reminder_daily_budget') IS NOT NULL"},
	{"005_stripe_subscription_billing.sql", "SELECT EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass('users') AND attname='stripe_checkout_attempt' AND NOT attisdropped)"},
}

func Apply(ctx context.Context, databaseURL, directory string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialize releases and recognize deployments that ran the original SQL files directly.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('invoice-chaser-migrations'))"); err != nil {
		return err
	}
	for _, migration := range schema {
		var applied bool
		if err := tx.QueryRow(ctx, migration.applied).Scan(&applied); err != nil {
			return fmt.Errorf("check %s: %w", migration.file, err)
		}
		if applied {
			continue
		}
		source, err := os.ReadFile(filepath.Join(directory, migration.file))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(source), pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("run %s: %w", migration.file, err)
		}
	}
	return tx.Commit(ctx)
}
