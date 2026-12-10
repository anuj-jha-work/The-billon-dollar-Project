ALTER TABLE users
    ADD COLUMN stripe_billing_customer_id TEXT UNIQUE,
    ADD COLUMN stripe_subscription_status TEXT,
    ADD COLUMN stripe_checkout_attempt UUID,
    ADD COLUMN stripe_checkout_session_id TEXT;
