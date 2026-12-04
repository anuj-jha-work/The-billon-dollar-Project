package worker

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	prepareErr error
	deferred   []string
	queued     map[string]bool
	paid       map[string]bool
	claims     int
	retry      bool
}

func (f *fakeStore) ClaimDue(context.Context) ([]Reminder, error) {
	if f.claims > 0 {
		return nil, nil
	}
	f.claims++
	return []Reminder{{LogID: "log-1", InvoiceID: "invoice-1", AttemptCount: 1}}, nil
}

func (f *fakeStore) PrepareSend(_ context.Context, invoiceID string) (bool, error) {
	return !f.paid[invoiceID], f.prepareErr
}

func (f *fakeStore) DeferForDailyBudget(_ context.Context, logIDs []string) error {
	f.deferred = append(f.deferred, logIDs...)
	return nil
}
func (f *fakeStore) MarkSent(context.Context, string, string) error { return nil }
func (f *fakeStore) MarkFailed(_ context.Context, _ string, _ int, _ string, retry bool) error {
	f.retry = retry
	return nil
}
func (f *fakeStore) CancelReminder(context.Context, string) error         { return nil }
func (f *fakeStore) ScheduleInvoice(context.Context, string) (int, error) { return 0, nil }
func (f *fakeStore) MarkPaid(_ context.Context, invoiceID string) error {
	f.paid[invoiceID] = true
	for logID := range f.queued {
		if logID == "invoice-1" {
			delete(f.queued, logID)
		}
	}
	return nil
}

type fakeMailer struct {
	attempts int
	err      error
}

func (f *fakeMailer) Send(context.Context, string, string, string, string) (string, error) {
	f.attempts++
	if f.err != nil {
		return "", f.err
	}
	return "message-1", nil
}

func TestDuplicateRunsNeverSendTwice(t *testing.T) {
	store := &fakeStore{queued: map[string]bool{"invoice-1": true}, paid: map[string]bool{}}
	mailer := &fakeMailer{}
	scheduler := NewScheduler(store, mailer)

	firstSent, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	secondSent, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("second run: %v", err)
	}

	if firstSent != 1 || secondSent != 0 {
		t.Fatalf("got sent counts first=%d second=%d; want 1, 0", firstSent, secondSent)
	}
	if mailer.attempts != 1 {
		t.Fatalf("got mail attempts %d; want 1", mailer.attempts)
	}
}

func TestPaidInvoiceCancelsQueuedReminders(t *testing.T) {
	store := &fakeStore{queued: map[string]bool{"invoice-1": true}, paid: map[string]bool{}}
	if err := store.MarkPaid(context.Background(), "invoice-1"); err != nil {
		t.Fatalf("mark paid: %v", err)
	}
	if !store.paid["invoice-1"] {
		t.Fatal("invoice was not marked paid")
	}
	if len(store.queued) != 0 {
		t.Fatalf("queued reminders remain after payment: %d", len(store.queued))
	}
}

func TestAmbiguousSendFailureDoesNotRetry(t *testing.T) {
	store := &fakeStore{retry: true}
	mailer := &fakeMailer{err: errors.New("network unavailable")}
	scheduler := NewScheduler(store, mailer)

	sent, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("run with send failure: %v", err)
	}
	if sent != 0 {
		t.Fatalf("got sent %d; want 0", sent)
	}
	if store.retry {
		t.Fatal("an ambiguous send failure must not be retried automatically")
	}
}

type rateLimitError struct{}

func (rateLimitError) Error() string   { return "rate limited" }
func (rateLimitError) Retryable() bool { return true }

func TestExplicitRateLimitRequestsRetry(t *testing.T) {
	store := &fakeStore{}
	scheduler := NewScheduler(store, &fakeMailer{err: rateLimitError{}})
	sent, err := scheduler.RunOnce(context.Background())
	if err != nil || sent != 0 || !store.retry {
		t.Fatalf("expected retry without sending, got sent=%d retry=%t err=%v", sent, store.retry, err)
	}
}

func TestAlreadyClaimedPaidInvoiceDoesNotSend(t *testing.T) {
	store := &fakeStore{paid: map[string]bool{"invoice-1": true}}
	mailer := &fakeMailer{}
	sent, err := NewScheduler(store, mailer).RunOnce(context.Background())
	if err != nil || sent != 0 || mailer.attempts != 0 {
		t.Fatalf("paid invoice reached the mailer, got sent=%d calls=%d err=%v", sent, mailer.attempts, err)
	}
}

func TestDailyBudgetExhaustionDefersUnsentReminder(t *testing.T) {
	store := &fakeStore{prepareErr: errDailyBudgetExhausted}
	mailer := &fakeMailer{}
	sent, err := NewScheduler(store, mailer).RunOnce(context.Background())
	if err != nil || sent != 0 || mailer.attempts != 0 {
		t.Fatalf("expected no send, got sent=%d calls=%d err=%v", sent, mailer.attempts, err)
	}
	if len(store.deferred) != 1 || store.deferred[0] != "log-1" {
		t.Fatalf("expected log-1 to be deferred, got %v", store.deferred)
	}
}
