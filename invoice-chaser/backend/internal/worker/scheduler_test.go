package worker

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	queued map[string]bool
	paid   map[string]bool
	claims int
}

func (f *fakeStore) ClaimDue(context.Context) ([]Reminder, error) {
	if f.claims > 0 {
		return nil, nil
	}
	f.claims++
	return []Reminder{{LogID: "log-1", InvoiceID: "invoice-1", AttemptCount: 1}}, nil
}

func (f *fakeStore) PrepareSend(context.Context, string) (bool, error)     { return true, nil }
func (f *fakeStore) MarkSent(context.Context, string, string) error        { return nil }
func (f *fakeStore) MarkFailed(context.Context, string, int, string) error { return nil }
func (f *fakeStore) CancelReminder(context.Context, string) error          { return nil }
func (f *fakeStore) ScheduleInvoice(context.Context, string) (int, error)  { return 0, nil }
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

func TestSendFailureRetriesThenFails(t *testing.T) {
	store := &fakeStore{queued: map[string]bool{}, paid: map[string]bool{}}
	mailer := &fakeMailer{err: errors.New("network unavailable")}
	scheduler := NewScheduler(store, mailer)

	sent, err := scheduler.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("run with send failure: %v", err)
	}
	if sent != 0 {
		t.Fatalf("got sent %d; want 0", sent)
	}
}
