CREATE TABLE IF NOT EXISTS rental_fixed_fee_snapshots (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    policy_revision bigint NOT NULL,
    daily_rate integer NOT NULL CHECK (daily_rate >= 0),
    round_to_thousand boolean NOT NULL,
    PRIMARY KEY (workspace_id, rental_contract_id),
    FOREIGN KEY (workspace_id, rental_contract_id) REFERENCES rental_custody(workspace_id, rental_contract_id) ON DELETE CASCADE

);
ALTER TABLE rental_fixed_fee_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_fixed_fee_snapshots FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS read_fixed_fee_snapshot ON rental_fixed_fee_snapshots;
CREATE POLICY read_fixed_fee_snapshot ON rental_fixed_fee_snapshots FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS pin_fixed_fee_snapshot ON rental_fixed_fee_snapshots;
CREATE POLICY pin_fixed_fee_snapshot ON rental_fixed_fee_snapshots FOR INSERT TO umnia_custody_snapshot
    WITH CHECK (app.component_permission(workspace_id,'manage_business_data'));
GRANT SELECT ON rental_fixed_fee_snapshots TO umnia_business;
GRANT INSERT ON rental_fixed_fee_snapshots TO umnia_custody_snapshot;
GRANT SELECT (method,rate_value,rounding_enabled) ON rental_late_fee_settings TO umnia_custody_snapshot;

CREATE OR REPLACE FUNCTION app.pin_fixed_fee() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF nullif(current_setting('app.current_workspace_id', true),'') IS NULL THEN RETURN NULL; END IF;
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    INSERT INTO public.rental_fixed_fee_snapshots
        SELECT NEW.workspace_id, NEW.rental_contract_id, p.revision, p.rate_value, p.rounding_enabled
        FROM (SELECT revision, method, rate_value, rounding_enabled FROM public.rental_late_fee_settings
              WHERE workspace_id=NEW.workspace_id ORDER BY revision DESC LIMIT 1) p
        WHERE p.method='fixed' AND p.rate_value > 0;
    RETURN NULL;
END;
$$;
GRANT CREATE ON SCHEMA app TO umnia_custody_snapshot;
ALTER FUNCTION app.pin_fixed_fee() OWNER TO umnia_custody_snapshot;
REVOKE CREATE ON SCHEMA app FROM umnia_custody_snapshot;
REVOKE ALL ON FUNCTION app.pin_fixed_fee() FROM PUBLIC;
CREATE OR REPLACE TRIGGER pin_fixed_fee AFTER INSERT ON rental_custody
    FOR EACH ROW EXECUTE FUNCTION app.pin_fixed_fee();

-- Only physically received items accrue a final charge. For sets each item's immutable
-- receipt carries the business date determined by its pinned courier rule.
CREATE OR REPLACE VIEW rental_late_charges WITH (security_invoker=true) AS
SELECT workspace_id,rental_contract_id,
       CASE WHEN round_to_thousand THEN round(subtotal/1000)*1000 ELSE subtotal END AS amount_minor
FROM (
    SELECT p.workspace_id,p.rental_contract_id,p.round_to_thousand,p.daily_rate::numeric *
        CASE WHEN s.rental_contract_id IS NULL THEN
            greatest((c.returned_at AT TIME ZONE 'Asia/Jakarta')::date - (f.ends_at AT TIME ZONE 'Asia/Jakarta')::date,0)
        ELSE coalesce((SELECT sum(cardinality(r.item_codes)::numeric *
                    greatest(r.effective_date - (f.ends_at AT TIME ZONE 'Asia/Jakarta')::date,0))
              FROM rental_component_receipts r WHERE r.workspace_id=p.workspace_id AND r.rental_contract_id=p.rental_contract_id
              AND r.effective_date IS NOT NULL),0) END AS subtotal
    FROM rental_fixed_fee_snapshots p
    JOIN rental_agreed_prices f USING (workspace_id,rental_contract_id)
    JOIN rental_custody c USING (workspace_id,rental_contract_id)
    LEFT JOIN rental_custody_sets s USING (workspace_id,rental_contract_id)
    WHERE f.currency='IDR'
) charge;
GRANT SELECT ON rental_late_charges TO umnia_business;
INSERT INTO schema_migrations(version) VALUES ('025_rental_late_charges') ON CONFLICT DO NOTHING;

