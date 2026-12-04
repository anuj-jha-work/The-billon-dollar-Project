CREATE OR REPLACE FUNCTION seed_default_reminder_rules(p_user_id UUID)
RETURNS VOID
LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO reminder_rules (
        user_id,
        step,
        offset_days,
        send_hour_utc,
        subject_template,
        body_template,
        is_active
    ) VALUES
        (
            p_user_id,
            1,
            -3,
            9,
            'Upcoming invoice {{invoice_number}} ({{amount}}) due on {{due_date}}',
            'Hi {{client_name}}, just a quick heads-up that invoice {{invoice_number}} for {{amount}} is scheduled for {{due_date}}. You can review and pay securely anytime here: {{payment_url}} — Best, {{business_name}}',
            TRUE
        ),
        (
            p_user_id,
            2,
            0,
            9,
            'Invoice {{invoice_number}} is due today — {{business_name}}',
            'Hi {{client_name}}, invoice {{invoice_number}} for {{amount}} is due today ({{due_date}}). Use this direct link to complete payment in seconds: {{payment_url}}. Let me know if you need anything! — {{business_name}}',
            TRUE
        ),
        (
            p_user_id,
            3,
            3,
            9,
            'Quick follow-up: Invoice {{invoice_number}} ({{amount}})',
            'Hi {{client_name}}, I wanted to bump this up in your inbox in case it slipped past—invoice {{invoice_number}} for {{amount}} was due on {{due_date}}. You can settle it here: {{payment_url}}. Thanks, {{business_name}}',
            TRUE
        ),
        (
            p_user_id,
            4,
            7,
            9,
            'Action required: Overdue invoice {{invoice_number}} ({{amount}})',
            'Hi {{client_name}}, invoice {{invoice_number}} for {{amount}} is now 7 days past due ({{due_date}}). Please arrange payment today via {{payment_url}} or reply directly to this email if there is an issue on your end. — {{business_name}}',
            TRUE
        )
    ON CONFLICT (user_id, step) DO NOTHING;
END;
$$;

CREATE OR REPLACE FUNCTION seed_default_reminder_rules_for_user()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    PERFORM seed_default_reminder_rules(NEW.id);
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_seed_default_reminder_rules ON users;
CREATE TRIGGER trg_seed_default_reminder_rules
AFTER INSERT ON users
FOR EACH ROW
EXECUTE FUNCTION seed_default_reminder_rules_for_user();