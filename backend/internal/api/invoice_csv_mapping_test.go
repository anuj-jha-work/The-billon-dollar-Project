package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInvoiceCSVMapping(t *testing.T) {
	header := []string{" Customer ", "Email", "Reference", "Subtotal", "Currency", "Due", "Pay"}
	valid := `{"client_name":0,"client_email":1,"invoice_number":2,"amount":3,"currency":4,"due_date":5,"payment_url":6}`
	cases := []struct {
		name    string
		header  []string
		mapping string
		ok      bool
	}{
		{"mapped names", header, valid, true},
		{"template names", invoiceCSVColumns[:], "", true},
		{"missing headers", header, "", false},
		{"ambiguous header", append(append([]string{}, invoiceCSVColumns[:]...), " AMOUNT "), "", false},
		{"out of bounds", header, strings.Replace(valid, ":6", ":7", 1), false},
		{"duplicate selection", header, strings.Replace(valid, ":6", ":5", 1), false},
		{"unknown key", header, strings.Replace(valid, "amount", "subtotal", 1), false},
		{"null selection", header, strings.Replace(valid, ":0", ":null", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mapping, err := invoiceCSVMapping(tc.header, tc.mapping)
			if (err == nil) != tc.ok {
				t.Fatalf("mapping = %v, err = %v", mapping, err)
			}
			if tc.ok && (mapping["amount"] != 3 || mapping["payment_url"] != 6) {
				t.Fatalf("unexpected mapping: %v", mapping)
			}
		})
	}
}

func TestInvoiceCSVRejectsTooManyRowsBeforeWriting(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", "invoices.csv")
	if err != nil {
		t.Fatal(err)
	}
	validRows := strings.Repeat("\nClient,client@example.test,INV-1,10.00,INR,2026-12-10,https://example.test/pay", 501)
	if _, err := file.Write([]byte(strings.Join(invoiceCSVColumns[:], ",") + validRows)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/invoices/import-csv", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	(&Server{}).importCSV(response, request)
	var problem struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil || response.Code != http.StatusBadRequest || problem.Error.Code != "too_many_rows" {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}
