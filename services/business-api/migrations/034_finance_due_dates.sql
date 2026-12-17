ALTER TABLE finance_expenses ADD COLUMN IF NOT EXISTS due_date date
    CHECK (due_date IS NULL OR (kind IN ('borrow','lend') AND reverses_id IS NULL
      AND due_date BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'));
GRANT INSERT(due_date) ON finance_expenses TO umnia_business;
INSERT INTO schema_migrations(version) VALUES ('034_finance_due_dates') ON CONFLICT DO NOTHING;
