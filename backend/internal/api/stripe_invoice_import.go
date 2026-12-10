package api

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const stripeInvoiceWorkspaceKey = "invoice_chaser_workspace_id"

var (
	workspaceIDPattern             = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	errStripeInvoiceDetails        = errors.New("Expected a tagged Stripe invoice with an email, due date, supported currency, positive total and hosted invoice URL.")
	errStripeInvoiceNumberConflict = errors.New("This workspace already uses the Stripe invoice number on a different invoice.")
)

type stripeInvoice struct {
	ID               string            `json:"id"`
	Number           string            `json:"number"`
	CustomerName     string            `json:"customer_name"`
	CustomerEmail    string            `json:"customer_email"`
	AmountDue        int64             `json:"amount_due"`
	Currency         string            `json:"currency"`
	DueDate          int64             `json:"due_date"`
	HostedInvoiceURL string            `json:"hosted_invoice_url"`
	CollectionMethod string            `json:"collection_method"`
	Status           string            `json:"status"`
	Metadata         map[string]string `json:"metadata"`
}

func (s *Server) processStripeInvoice(ctx context.Context, event stripeEvent, invoice stripeInvoice) (string, error) {
	workspaceID := invoice.Metadata[stripeInvoiceWorkspaceKey]
	autoImport := workspaceID != "" && invoice.CollectionMethod == "send_invoice"
	paid := event.Type == "invoice.paid" || invoice.Status == "paid"
	if paid && !autoImport {
		err := s.applyInvoicePaid(ctx, "STRIPE", invoice.ID, event.ID)
		if !errors.Is(err, pgx.ErrNoRows) {
			return "processed", err
		}
	}
	// Subscription and automatic-charge invoices do not belong in reminder sequences.
	if !autoImport {
		return "ignored", nil
	}
	input, due, err := stripeInvoiceInput(invoice, workspaceID)
	if err != nil {
		return "", err
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var invoiceID string
	err = tx.QueryRow(ctx, `
INSERT INTO invoices (user_id, external_source, external_invoice_id, client_name, client_email, invoice_number,
                      amount_cents, currency, due_date, payment_url, status, paid_at)
SELECT id, 'STRIPE', $2, $3, $4, $5, $6, $7, $8, $9,
       CASE WHEN $10 THEN 'PAID'::invoice_status ELSE 'PENDING'::invoice_status END,
       CASE WHEN $10 THEN NOW() END
FROM users WHERE id = $1
ON CONFLICT DO NOTHING
RETURNING id::text`, workspaceID, input.StripeInvoiceID, input.ClientName, input.ClientEmail,
		input.InvoiceNumber, input.AmountCents, input.Currency, due, input.PaymentURL, paid).Scan(&invoiceID)
	if errors.Is(err, pgx.ErrNoRows) {
		var existingOwner string
		err = tx.QueryRow(ctx, `
SELECT id::text, user_id::text FROM invoices
WHERE external_source = 'STRIPE' AND external_invoice_id = $1
FOR UPDATE`, invoice.ID).Scan(&invoiceID, &existingOwner)
		if errors.Is(err, pgx.ErrNoRows) {
			var workspaceExists bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM users WHERE id = $1)", workspaceID).Scan(&workspaceExists); err != nil {
				return "", err
			}
			if !workspaceExists {
				return "ignored", nil
			}
			return "", errStripeInvoiceNumberConflict
		}
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(existingOwner, workspaceID) {
			return "", errStripeInvoiceNumberConflict
		}
	} else if err != nil {
		return "", err
	} else if !paid {
		if _, err := materializeReminders(ctx, tx, invoiceID, false); err != nil {
			return "", err
		}
	}

	if paid {
		if err := markInvoicePaidFromEvent(ctx, tx, invoiceID, "STRIPE", event.ID); err != nil {
			return "", err
		}
	}
	return "processed", tx.Commit(ctx)
}

func stripeInvoiceInput(invoice stripeInvoice, workspaceID string) (invoiceInput, time.Time, error) {
	due := time.Unix(invoice.DueDate, 0).UTC()
	currency := strings.ToUpper(invoice.Currency)
	switch currency {
	case "AUD", "CAD", "EUR", "GBP", "INR", "NZD", "SGD", "USD":
	default:
		return invoiceInput{}, time.Time{}, errStripeInvoiceDetails
	}
	input := invoiceInput{
		ClientName: strings.TrimSpace(invoice.CustomerName), ClientEmail: strings.TrimSpace(invoice.CustomerEmail),
		InvoiceNumber: strings.TrimSpace(invoice.Number), AmountCents: invoice.AmountDue, Currency: currency,
		DueDate: due.Format(time.DateOnly), PaymentURL: strings.TrimSpace(invoice.HostedInvoiceURL),
		StripeInvoiceID: invoice.ID,
	}
	if input.ClientName == "" {
		input.ClientName = input.ClientEmail
	}
	if input.InvoiceNumber == "" {
		input.InvoiceNumber = invoice.ID
	}
	if invoice.DueDate <= 0 || !workspaceIDPattern.MatchString(workspaceID) || validateInvoice(input) != "" {
		return invoiceInput{}, time.Time{}, errStripeInvoiceDetails
	}
	return input, due, nil
}
