CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TYPE invoice_status AS ENUM ('PENDING', 'OVERDUE', 'PAID', 'PAUSED', 'CANCELLED');
CREATE TYPE reminder_status AS ENUM ('QUEUED', 'PROCESSING', 'SENT', 'CANCELLED', 'FAILED');
CREATE TYPE plan_tier AS ENUM ('TRIAL', 'STARTER_MONTHLY', 'PRO_MONTHLY', 'LIFETIME');

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    auth_provider_id TEXT UNIQUE NOT NULL,
    email TEXT UNIQUE NOT NULL,
    business_name TEXT NOT NULL DEFAULT '',
    reply_to_email TEXT NOT NULL,
    brand_color TEXT NOT NULL DEFAULT '#1d4ed8',
    plan plan_tier NOT NULL DEFAULT 'TRIAL',
    trial_ends_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '14 days'),
    subscription_id TEXT,
    stripe_webhook_secret TEXT,
    razorpay_webhook_secret TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    external_source TEXT NOT NULL DEFAULT 'MANUAL',
    external_invoice_id TEXT,
    client_name TEXT NOT NULL,
    client_email TEXT NOT NULL,
    invoice_number TEXT NOT NULL,
    amount_cents BIGINT NOT NULL CHECK (amount_cents > 0),
    currency CHAR(3) NOT NULL DEFAULT 'USD',
    due_date DATE NOT NULL,
    payment_url TEXT NOT NULL,
    status invoice_status NOT NULL DEFAULT 'PENDING',
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, invoice_number)
);

CREATE INDEX idx_invoices_user_status ON invoices(user_id, status);
CREATE INDEX idx_invoices_external
    ON invoices(external_source, external_invoice_id)
    WHERE external_invoice_id IS NOT NULL;

CREATE TABLE reminder_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    step SMALLINT NOT NULL CHECK (step BETWEEN 1 AND 6),
    offset_days INTEGER NOT NULL,
    send_hour_utc SMALLINT NOT NULL DEFAULT 9 CHECK (send_hour_utc BETWEEN 0 AND 23),
    subject_template TEXT NOT NULL,
    body_template TEXT NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, step)
);

CREATE TABLE reminder_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invoice_id UUID NOT NULL REFERENCES invoices(id) ON DELETE CASCADE,
    rule_id UUID NOT NULL REFERENCES reminder_rules(id) ON DELETE CASCADE,
    status reminder_status NOT NULL DEFAULT 'QUEUED',
    scheduled_for TIMESTAMPTZ NOT NULL,
    sent_at TIMESTAMPTZ,
    attempt_count SMALLINT NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    provider_message_id TEXT,
    error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (invoice_id, rule_id)
);

CREATE INDEX idx_reminder_logs_due
    ON reminder_logs(status, scheduled_for)
    WHERE status IN ('QUEUED', 'PROCESSING');