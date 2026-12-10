package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type invoiceInput struct {
	ClientName      string `json:"client_name"`
	ClientEmail     string `json:"client_email"`
	InvoiceNumber   string `json:"invoice_number"`
	AmountCents     int64  `json:"amount_cents"`
	Currency        string `json:"currency"`
	DueDate         string `json:"due_date"`
	PaymentURL      string `json:"payment_url"`
	StripeInvoiceID string `json:"stripe_invoice_id"`
	RazorpayID      string `json:"razorpay_id"`
}

var invoiceCSVColumns = [...]string{"client_name", "client_email", "invoice_number", "amount", "currency", "due_date", "payment_url"}

func (s *Server) listInvoices(w http.ResponseWriter, r *http.Request) {
	page := queryInt(r, "page", 1, 1, 100000)
	pageSize := queryInt(r, "page_size", 25, 1, 100)
	status := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	search := strings.TrimSpace(r.URL.Query().Get("search"))

	rows, err := s.db.Query(r.Context(), `
SELECT i.id::text, i.client_name, i.client_email, i.invoice_number,
       i.amount_cents, i.currency, i.due_date, i.payment_url, i.status,
       i.paid_at,
       (SELECT MIN(rl.scheduled_for) FROM reminder_logs rl
        WHERE rl.invoice_id = i.id AND rl.status = 'QUEUED') AS next_reminder_at,
       EXISTS (SELECT 1 FROM reminder_logs rl
               WHERE rl.invoice_id = i.id AND rl.status = 'FAILED')
FROM invoices i
WHERE i.user_id = $1
  AND ($2 = '' OR i.status::text = $2)
  AND ($3 = '' OR i.client_name ILIKE '%' || $3 || '%' OR i.invoice_number ILIKE '%' || $3 || '%')
ORDER BY i.due_date ASC, i.created_at DESC
LIMIT $4 OFFSET $5`, userIDFromContext(r.Context()), status, search, pageSize, (page-1)*pageSize)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invoices_failed", "Unable to load invoices.")
		return
	}
	defer rows.Close()

	type invoiceResponse struct {
		ID                string     `json:"id"`
		ClientName        string     `json:"client_name"`
		ClientEmail       string     `json:"client_email"`
		InvoiceNumber     string     `json:"invoice_number"`
		AmountCents       int64      `json:"amount_cents"`
		Currency          string     `json:"currency"`
		DueDate           time.Time  `json:"due_date"`
		PaymentURL        string     `json:"payment_url"`
		Status            string     `json:"status"`
		PaidAt            *time.Time `json:"paid_at,omitempty"`
		NextReminderAt    *time.Time `json:"next_reminder_at,omitempty"`
		HasFailedReminder bool       `json:"has_failed_reminder"`
	}
	invoices := make([]invoiceResponse, 0)
	for rows.Next() {
		var invoice invoiceResponse
		if err := rows.Scan(
			&invoice.ID, &invoice.ClientName, &invoice.ClientEmail,
			&invoice.InvoiceNumber, &invoice.AmountCents, &invoice.Currency,
			&invoice.DueDate, &invoice.PaymentURL, &invoice.Status,
			&invoice.PaidAt, &invoice.NextReminderAt, &invoice.HasFailedReminder,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "invoices_failed", "Unable to read invoice data.")
			return
		}
		invoices = append(invoices, invoice)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "invoices_failed", "Unable to read invoice data.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": invoices, "page": page, "page_size": pageSize})
}

func (s *Server) createInvoice(w http.ResponseWriter, r *http.Request) {
	var input invoiceInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Provide a valid invoice request.")
		return
	}
	input.StripeInvoiceID = strings.TrimSpace(input.StripeInvoiceID)
	input.RazorpayID = strings.TrimSpace(input.RazorpayID)
	if message := validateInvoice(input); message != "" {
		writeError(w, http.StatusBadRequest, "validation_error", message)
		return
	}
	dueDate, _ := time.Parse(time.DateOnly, input.DueDate)
	input.Currency = strings.ToUpper(input.Currency)
	if input.Currency == "" {
		input.Currency = "USD"
	}
	externalSource := "MANUAL"
	var externalInvoiceID *string
	if input.StripeInvoiceID != "" {
		externalSource = "STRIPE"
		externalInvoiceID = &input.StripeInvoiceID
	} else if input.RazorpayID != "" {
		externalSource = "RAZORPAY"
		externalInvoiceID = &input.RazorpayID
	}

	tx, err := s.db.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invoice_create_failed", "Unable to create invoice.")
		return
	}
	defer tx.Rollback(r.Context())

	var invoiceID string
	err = tx.QueryRow(r.Context(), `
INSERT INTO invoices (user_id, external_source, external_invoice_id, client_name, client_email, invoice_number, amount_cents, currency, due_date, payment_url)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (user_id, invoice_number) DO NOTHING
RETURNING id::text`, userIDFromContext(r.Context()), externalSource, externalInvoiceID,
		strings.TrimSpace(input.ClientName), strings.TrimSpace(input.ClientEmail),
		strings.TrimSpace(input.InvoiceNumber), input.AmountCents, input.Currency,
		dueDate, strings.TrimSpace(input.PaymentURL)).Scan(&invoiceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "duplicate_invoice", "An invoice with this number already exists.")
		return
	}
	var constraintError *pgconn.PgError
	if errors.As(err, &constraintError) && constraintError.Code == "23505" && constraintError.ConstraintName == "idx_invoices_external_unique" {
		if externalSource == "RAZORPAY" {
			writeError(w, http.StatusConflict, "duplicate_razorpay_id", "This Razorpay invoice or payment link is already linked.")
			return
		}
		writeError(w, http.StatusConflict, "duplicate_stripe_invoice", "This Stripe invoice ID is already linked.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "invoice_create_failed", "Unable to create invoice.")
		return
	}
	if _, err := materializeReminders(r.Context(), tx, invoiceID, false); err != nil {
		writeError(w, http.StatusInternalServerError, "schedule_failed", "Invoice was not saved because reminders could not be scheduled.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "invoice_create_failed", "Unable to save invoice.")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": invoiceID, "status": "PENDING"})
}

func (s *Server) importCSV(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file_required", "Choose a CSV file to import.")
		return
	}
	defer file.Close()

	contents, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_csv", "Unable to read the CSV file.")
		return
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(contents, []byte("\xef\xbb\xbf"))))
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_csv", "The CSV file is empty or invalid.")
		return
	}
	headerMap, err := invoiceCSVMapping(header, r.FormValue("column_mapping"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_csv_headers", err.Error())
		return
	}

	// Check the upload limit before any invoice transactions commit.
	var records [][]string
	for {
		record, readErr := reader.Read()
		if errors.Is(readErr, io.EOF) {
			break
		}
		if len(records) == 500 {
			writeError(w, http.StatusBadRequest, "too_many_rows", "CSV uploads may contain at most 500 invoices.")
			return
		}
		if readErr != nil {
			record = nil
		}
		records = append(records, record)
	}

	imported, skipped := 0, 0
	rowErrors := make([]map[string]any, 0)
	for index, record := range records {
		rowNumber := index + 2
		if record == nil {
			rowErrors = append(rowErrors, map[string]any{"row": rowNumber, "message": "Malformed CSV row."})
			continue
		}
		if len(record) != len(header) {
			rowErrors = append(rowErrors, map[string]any{"row": rowNumber, "message": "CSV row has a different number of columns than the header."})
			continue
		}
		value := func(column string) string { return strings.TrimSpace(record[headerMap[column]]) }
		amountCents, amountErr := parseAmountCents(value("amount"))
		input := invoiceInput{
			ClientName: value("client_name"), ClientEmail: value("client_email"),
			InvoiceNumber: value("invoice_number"), Currency: strings.ToUpper(value("currency")),
			DueDate: value("due_date"), PaymentURL: value("payment_url"),
		}
		input.AmountCents = amountCents
		if amountErr != nil || validateInvoice(input) != "" {
			rowErrors = append(rowErrors, map[string]any{"row": rowNumber, "message": "Invalid invoice fields."})
			continue
		}
		if input.Currency == "" {
			input.Currency = "USD"
		}
		dueDate, _ := time.Parse(time.DateOnly, input.DueDate)
		tx, txErr := s.db.Begin(r.Context())
		if txErr != nil {
			writeError(w, http.StatusInternalServerError, "import_failed", "Unable to import invoices.")
			return
		}
		var invoiceID string
		txErr = tx.QueryRow(r.Context(), `
INSERT INTO invoices (user_id, external_source, client_name, client_email, invoice_number, amount_cents, currency, due_date, payment_url)
VALUES ($1, 'CSV', $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (user_id, invoice_number) DO NOTHING
RETURNING id::text`, userIDFromContext(r.Context()), input.ClientName, input.ClientEmail,
			input.InvoiceNumber, input.AmountCents, input.Currency, dueDate, input.PaymentURL).Scan(&invoiceID)
		if errors.Is(txErr, pgx.ErrNoRows) {
			_ = tx.Rollback(r.Context())
			skipped++
			continue
		}
		if txErr != nil {
			_ = tx.Rollback(r.Context())
			writeError(w, http.StatusInternalServerError, "import_failed", "Unable to import invoices.")
			return
		}
		if _, txErr = materializeReminders(r.Context(), tx, invoiceID, false); txErr != nil {
			_ = tx.Rollback(r.Context())
			rowErrors = append(rowErrors, map[string]any{"row": rowNumber, "message": "Unable to schedule reminders."})
			continue
		}
		if txErr = tx.Commit(r.Context()); txErr != nil {
			writeError(w, http.StatusInternalServerError, "import_failed", "Unable to import invoices.")
			return
		}
		imported++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"imported": imported, "skipped": skipped, "errors": rowErrors, "error_count": len(rowErrors),
	})
}

func invoiceCSVMapping(header []string, rawMapping string) (map[string]int, error) {
	mapping := make(map[string]int, len(invoiceCSVColumns))
	if rawMapping == "" {
		for _, field := range invoiceCSVColumns {
			for index, name := range header {
				if !strings.EqualFold(strings.TrimSpace(name), field) {
					continue
				}
				if _, exists := mapping[field]; exists {
					return nil, fmt.Errorf("multiple columns match %s; choose which one to import", field)
				}
				mapping[field] = index
			}
		}
	} else {
		var selected map[string]*int
		if err := json.Unmarshal([]byte(rawMapping), &selected); err != nil || len(selected) != len(invoiceCSVColumns) {
			return nil, errors.New("select a CSV column for every required invoice field")
		}
		for field, index := range selected {
			if index != nil {
				mapping[field] = *index
			}
		}
	}

	used := make(map[int]bool, len(invoiceCSVColumns))
	for _, field := range invoiceCSVColumns {
		index, exists := mapping[field]
		if !exists || index < 0 || index >= len(header) {
			return nil, fmt.Errorf("select a CSV column for %s", field)
		}
		if used[index] {
			return nil, errors.New("select a different CSV column for each invoice field")
		}
		used[index] = true
	}
	return mapping, nil
}

func (s *Server) updateInvoiceStatus(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Provide a valid status.")
		return
	}
	request.Status = strings.ToUpper(strings.TrimSpace(request.Status))
	if request.Status != "PAID" && request.Status != "PAUSED" && request.Status != "PENDING" {
		writeError(w, http.StatusBadRequest, "invalid_status", "Status must be PAID, PAUSED, or PENDING.")
		return
	}
	invoiceID := r.PathValue("id")
	var currentStatus string
	if err := s.db.QueryRow(r.Context(), "SELECT status::text FROM invoices WHERE id = $1 AND user_id = $2", invoiceID, userIDFromContext(r.Context())).Scan(&currentStatus); err != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Invoice not found.")
		return
	}
	if (currentStatus == "PAID" || currentStatus == "CANCELLED") && request.Status != currentStatus {
		writeError(w, http.StatusConflict, "terminal_invoice_status", "Paid or cancelled invoices cannot be reopened.")
		return
	}
	if request.Status == "PAID" {
		if err := s.reminders.MarkPaid(r.Context(), invoiceID); err != nil {
			writeError(w, http.StatusInternalServerError, "status_update_failed", "Unable to mark invoice paid.")
			return
		}
	} else {
		tx, err := s.db.Begin(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "status_update_failed", "Unable to update invoice.")
			return
		}
		defer tx.Rollback(r.Context())
		tag, err := tx.Exec(r.Context(), `
UPDATE invoices SET status = $1, updated_at = NOW()
WHERE id = $2 AND user_id = $3 AND status NOT IN ('PAID', 'CANCELLED')`,
			request.Status, invoiceID, userIDFromContext(r.Context()))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "status_update_failed", "Unable to update invoice.")
			return
		}
		if tag.RowsAffected() == 0 {
			writeError(w, http.StatusConflict, "terminal_invoice_status", "Paid or cancelled invoices cannot be reopened.")
			return
		}
		if _, err := tx.Exec(r.Context(), "UPDATE reminder_logs SET status = 'CANCELLED', updated_at = NOW() WHERE invoice_id = $1 AND status = 'QUEUED'", invoiceID); err != nil {
			writeError(w, http.StatusInternalServerError, "status_update_failed", "Unable to update reminder schedule.")
			return
		}
		if request.Status == "PENDING" {
			if _, err := materializeReminders(r.Context(), tx, invoiceID, true); err != nil {
				writeError(w, http.StatusInternalServerError, "schedule_failed", "Invoice was not resumed because reminders could not be scheduled.")
				return
			}
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "status_update_failed", "Unable to update invoice.")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": invoiceID, "status": request.Status})
}

func validateInvoice(input invoiceInput) string {
	if strings.TrimSpace(input.ClientName) == "" || strings.TrimSpace(input.InvoiceNumber) == "" {
		return "Client name and invoice number are required."
	}
	address, err := mail.ParseAddress(strings.TrimSpace(input.ClientEmail))
	if err != nil || address.Address != strings.TrimSpace(input.ClientEmail) {
		return "Enter a valid client email address."
	}
	if input.AmountCents <= 0 {
		return "Invoice amount must be greater than zero."
	}
	if input.Currency != "" && (len(input.Currency) != 3 || strings.ToUpper(input.Currency) != input.Currency) {
		return "Currency must be a three-letter uppercase code."
	}
	if input.Currency != "" {
		for _, character := range input.Currency {
			if character < 'A' || character > 'Z' {
				return "Currency must be a three-letter uppercase code."
			}
		}
	}
	if input.StripeInvoiceID != "" && (len(input.StripeInvoiceID) > 255 || !strings.HasPrefix(input.StripeInvoiceID, "in_")) {
		return "Stripe invoice ID must be a valid invoice ID beginning with in_."
	}
	if input.StripeInvoiceID != "" && input.RazorpayID != "" {
		return "Link either a Stripe invoice or a Razorpay invoice or payment link."
	}
	if input.RazorpayID != "" && !validRazorpayID(input.RazorpayID, "inv_") && !validRazorpayID(input.RazorpayID, "plink_") {
		return "Enter a Razorpay invoice or payment link ID beginning with inv_ or plink_."
	}
	if _, err := time.Parse(time.DateOnly, input.DueDate); err != nil {
		return "Due date must use YYYY-MM-DD format."
	}
	paymentURL, err := url.ParseRequestURI(strings.TrimSpace(input.PaymentURL))
	if err != nil || paymentURL.Scheme != "https" || paymentURL.Host == "" {
		return "Payment URL must be a valid HTTPS URL."
	}
	return ""
}

func parseAmountCents(value string) (int64, error) {
	whole, fraction, hasFraction := strings.Cut(value, ".")
	if whole == "" {
		return 0, fmt.Errorf("amount must include whole-number digits")
	}
	for _, digit := range whole {
		if digit < '0' || digit > '9' {
			return 0, fmt.Errorf("amount must contain only decimal digits")
		}
	}
	if hasFraction {
		if len(fraction) == 0 || len(fraction) > 2 {
			return 0, fmt.Errorf("amount must have one or two fractional digits")
		}
		for _, digit := range fraction {
			if digit < '0' || digit > '9' {
				return 0, fmt.Errorf("amount must contain only decimal digits")
			}
		}
	}

	wholeUnits, err := strconv.ParseUint(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse amount whole units: %w", err)
	}
	fractionalCents := uint64(0)
	if hasFraction {
		fractionalCents, err = strconv.ParseUint(fraction, 10, 8)
		if err != nil {
			return 0, fmt.Errorf("parse amount fractional units: %w", err)
		}
		if len(fraction) == 1 {
			fractionalCents *= 10
		}
	}
	maxInt64 := uint64(1<<63 - 1)
	if wholeUnits > (maxInt64-fractionalCents)/100 {
		return 0, fmt.Errorf("amount exceeds the supported range")
	}
	return int64(wholeUnits*100 + fractionalCents), nil
}

func materializeReminders(ctx context.Context, tx pgx.Tx, invoiceID string, resumeCancelled bool) (int64, error) {
	tag, err := tx.Exec(ctx, `
INSERT INTO reminder_logs (invoice_id, rule_id, scheduled_for)
SELECT i.id, rr.id, GREATEST(scheduled.send_at, NOW() + INTERVAL '5 minutes')
FROM invoices i
JOIN reminder_rules rr ON rr.user_id = i.user_id AND rr.is_active = TRUE
CROSS JOIN LATERAL (
    SELECT ((i.due_date + rr.offset_days)::timestamp AT TIME ZONE 'UTC')
        + rr.send_hour_utc * INTERVAL '1 hour' AS send_at
) scheduled
WHERE i.id = $1
  AND scheduled.send_at > NOW() - INTERVAL '24 hours'
ON CONFLICT (invoice_id, rule_id) DO UPDATE
SET status = 'QUEUED', scheduled_for = EXCLUDED.scheduled_for,
    attempt_count = 0, error_message = NULL, updated_at = NOW()
WHERE $2::boolean AND reminder_logs.status = 'CANCELLED'`, invoiceID, resumeCancelled)
	if err != nil {
		return 0, fmt.Errorf("materialize reminder logs: %w", err)
	}
	return tag.RowsAffected(), nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, destination any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("request contains trailing JSON data")
	}
	return nil
}

func queryInt(r *http.Request, key string, fallback, min, max int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || value < min || value > max {
		return fallback
	}
	return value
}
