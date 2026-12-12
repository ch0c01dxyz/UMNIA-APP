-- Finite schedules override the item's default for their half-open interval.
-- Default changes are append-only. The newest one at the rental start wins.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM schema_migrations WHERE version = '019_billing_periods') THEN
        RETURN;
    END IF;
    ALTER TABLE price_versions
        ADD COLUMN billing_period text NOT NULL DEFAULT 'day'
            CHECK (billing_period IN ('day', 'week', 'month')),
        ALTER COLUMN valid_to DROP NOT NULL,
        ADD CHECK (valid_to IS NOT NULL OR valid_from = recorded_at),
        DROP CONSTRAINT price_versions_no_overlap,
        ADD CONSTRAINT price_versions_no_overlap EXCLUDE USING gist
            (workspace_id WITH =, catalog_item_id WITH =, price_list_id WITH =,
             tstzrange(valid_from, valid_to, '[)') WITH &&) WHERE (valid_to IS NOT NULL);
    CREATE UNIQUE INDEX price_versions_default_start_idx
        ON price_versions (workspace_id, catalog_item_id, price_list_id, valid_from)
        WHERE valid_to IS NULL;
    ALTER TABLE rental_agreed_prices DROP CONSTRAINT rental_agreed_prices_rule_check,
        ADD CONSTRAINT rental_agreed_prices_rule_check CHECK (pricing_rule_version_id IN
            ('elapsed_24h_ceil_v1', 'elapsed_7d_ceil_v1', 'calendar_month_jakarta_ceil_v1'));
    INSERT INTO schema_migrations(version) VALUES ('019_billing_periods');
END $$;
