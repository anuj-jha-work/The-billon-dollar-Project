package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/mail"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"invoice-chaser/internal/api"
	"invoice-chaser/internal/config"
	"invoice-chaser/internal/mailer"
	"invoice-chaser/internal/migrations"
	"invoice-chaser/internal/worker"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	runRemindersOnce := flag.Bool("run-reminders-once", false, "process one reminder batch and exit")
	migrate := flag.Bool("migrate", false, "apply database migrations from the repository root and exit")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *migrate {
		migrationCtx, cancel := context.WithTimeout(ctx, 50*time.Second)
		defer cancel()
		if err := migrations.Apply(migrationCtx, cfg.DatabaseURL, "migrations"); err != nil {
			log.Fatalf("apply database migrations: %v", err)
		}
		log.Print("database migrations complete")
		return
	}

	if *runRemindersOnce {
		from, err := mail.ParseAddress(cfg.ResendFromEmail)
		if err != nil || cfg.ResendAPIKey == "" || strings.HasSuffix(strings.ToLower(from.Address), "@resend.dev") {
			log.Fatal("one-shot reminders require a Resend API key and a verified custom From identity")
		}
		store, err := worker.NewPostgresStore(cfg.DatabaseURL)
		if err != nil {
			log.Fatalf("create reminder store: %v", err)
		}
		defer store.Close()
		scheduler := worker.NewScheduler(store, mailer.NewResend(cfg.ResendAPIKey, cfg.ResendFromEmail))
		sent, err := scheduler.RunOnce(ctx)
		if err != nil {
			log.Fatalf("reminder run failed: %v", err)
		}
		log.Printf("reminder run complete, accepted by provider: %d", sent)
		return
	}

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("create database pool: %v", err)
	}
	defer db.Close()
	if err := db.Ping(ctx); err != nil {
		log.Fatalf("connect to database: %v", err)
	}

	reminderStore, err := worker.NewPostgresStore(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("create reminder store: %v", err)
	}
	defer reminderStore.Close()

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           api.NewRouter(cfg, db, reminderStore),
		ReadHeaderTimeout: 5 * time.Second,
	}

	if os.Getenv("REMINDER_TICKER_DISABLED") != "true" && cfg.ResendAPIKey != "" && cfg.ResendFromEmail != "" {
		scheduler := worker.NewScheduler(reminderStore, mailer.NewResend(cfg.ResendAPIKey, cfg.ResendFromEmail))
		go runScheduler(ctx, scheduler)
	}

	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrors <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		log.Printf("http server failed: %v", err)
		stop()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown server: %v", err)
	}
}

func runScheduler(ctx context.Context, scheduler *worker.Scheduler) {
	run := func() {
		sent, err := scheduler.RunOnce(ctx)
		if err != nil {
			log.Printf("reminder worker failed: %v", err)
			return
		}
		if sent > 0 {
			log.Printf("sent %d invoice reminders", sent)
		}
	}
	run()
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
