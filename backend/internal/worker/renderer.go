package worker

import "strings"

type TemplateVariables struct {
	ClientName    string
	InvoiceNumber string
	Amount        string
	DueDate       string
	PaymentURL    string
	BusinessName  string
}

func RenderTemplate(template string, variables TemplateVariables) string {
	replacements := map[string]string{
		"{{client_name}}":    variables.ClientName,
		"{{invoice_number}}": variables.InvoiceNumber,
		"{{amount}}":         variables.Amount,
		"{{due_date}}":       variables.DueDate,
		"{{payment_url}}":    variables.PaymentURL,
		"{{business_name}}":  variables.BusinessName,
	}

	rendered := template
	for placeholder, value := range replacements {
		rendered = strings.ReplaceAll(rendered, placeholder, value)
	}
	return rendered
}
