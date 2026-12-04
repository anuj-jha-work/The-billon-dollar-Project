CREATE TABLE reminder_daily_budget (
    utc_day DATE PRIMARY KEY,
    attempts INTEGER NOT NULL CHECK (attempts BETWEEN 1 AND 90)
);
