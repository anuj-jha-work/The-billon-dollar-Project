DROP INDEX IF EXISTS idx_invoices_external;

CREATE UNIQUE INDEX idx_invoices_external_unique
    ON invoices(external_source, external_invoice_id)
    WHERE external_invoice_id IS NOT NULL;

CREATE TABLE billing_webhook_events (
    provider TEXT NOT NULL CHECK (provider IN ('STRIPE', 'RAZORPAY', 'LEMONSQUEEZY')),
    event_id TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (provider, event_id)
);
