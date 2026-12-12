-- Existing agreements use the rate effective at rental start.
ALTER TABLE rental_agreed_prices ADD COLUMN IF NOT EXISTS use_current_rate boolean NOT NULL DEFAULT false;
INSERT INTO schema_migrations(version) VALUES ('020_current_quote_basis') ON CONFLICT DO NOTHING;
