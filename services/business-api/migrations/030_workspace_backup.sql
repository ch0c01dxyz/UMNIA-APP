-- The archive login is provisioned separately; the business role cannot inherit it.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_workspace_archive') THEN
        CREATE ROLE umnia_workspace_archive NOLOGIN NOINHERIT;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_workspace_archive' AND
        (rolsuper OR rolcreatedb OR rolcreaterole OR rolbypassrls OR rolreplication OR rolinherit))
        OR EXISTS (SELECT FROM pg_auth_members WHERE roleid='umnia_workspace_archive'::regrole OR member='umnia_workspace_archive'::regrole) THEN
        RAISE EXCEPTION 'unsafe workspace archive role';
    END IF;
END $$;

GRANT USAGE ON SCHEMA public,app TO umnia_workspace_archive;
GRANT EXECUTE ON FUNCTION app.component_permission(uuid,text),app.is_workspace_owner(uuid),app.is_member(uuid,uuid),app.has_permission(uuid,uuid,text) TO umnia_workspace_archive;
GRANT SELECT(id,owner_subject_id), UPDATE(id) ON workspaces TO umnia_workspace_archive;
GRANT SELECT ON module_registry TO umnia_workspace_archive;
GRANT INSERT(workspace_id,actor_subject_id,action,entity_type,entity_id,details) ON audit_events TO umnia_workspace_archive;

DO $$
DECLARE rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['parties','catalog_items','physical_assets','price_versions','rental_contracts','rental_agreed_prices','rental_holds','rental_late_fee_settings','asset_component_rosters','rental_custody','rental_custody_sets','rental_fixed_fee_snapshots','rental_component_receipts','rental_component_receipt_items','rental_damage_assessments','rental_exchanges','rental_payment_proposals','rental_payments','rental_payment_reversal_proposals','rental_payment_reversals','customer_deposit_adjustments','inventory_items','inventory_movements'] LOOP
        EXECUTE format('GRANT SELECT,INSERT ON public.%I TO umnia_workspace_archive',rel);
        EXECUTE format('DROP POLICY IF EXISTS archive_owner ON public.%I',rel);
        EXECUTE format('CREATE POLICY archive_owner ON public.%I TO umnia_workspace_archive USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id))',rel);
        EXECUTE format('DROP POLICY IF EXISTS archive_only_owner ON public.%I',rel);
        EXECUTE format('CREATE POLICY archive_only_owner ON public.%I AS RESTRICTIVE TO umnia_workspace_archive USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id))',rel);
    END LOOP;
END $$;

-- Posting hooks derive rows or values at the time of live operations. The signed
-- archive carries their original results. All PKs, FKs, exclusions, RLS and
-- checks still enforce consistency when the dedicated role appends missing data.

CREATE OR REPLACE TRIGGER inventory_items_tracking BEFORE INSERT ON inventory_items
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_stock_tracking();
CREATE OR REPLACE TRIGGER physical_assets_tracking BEFORE INSERT ON physical_assets
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_stock_tracking();
CREATE OR REPLACE TRIGGER inherit_courier_date_basis BEFORE INSERT ON rental_late_fee_settings
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.inherit_courier_date_basis();
CREATE OR REPLACE TRIGGER guard_component_roster BEFORE INSERT ON asset_component_rosters
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_component_roster();
CREATE OR REPLACE TRIGGER pin_custody_components AFTER INSERT ON rental_custody
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.pin_custody_components();
CREATE OR REPLACE TRIGGER record_component_receipt AFTER INSERT ON rental_component_receipts
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.record_component_receipt();
CREATE OR REPLACE TRIGGER apply_rental_exchange BEFORE INSERT ON rental_exchanges
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.apply_rental_exchange();
CREATE OR REPLACE TRIGGER check_customer_deposit BEFORE INSERT ON customer_deposit_adjustments
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_deposit_balance();
CREATE OR REPLACE TRIGGER check_customer_deposit_reversal BEFORE INSERT ON rental_payment_reversals
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_deposit_balance();
CREATE OR REPLACE TRIGGER pin_fixed_fee AFTER INSERT ON rental_custody
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.pin_fixed_fee();
CREATE OR REPLACE TRIGGER audit_rental_late_fee_settings AFTER INSERT ON rental_late_fee_settings
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.audit_rental_late_fee_settings();
CREATE OR REPLACE TRIGGER guard_rental_settings_write BEFORE INSERT ON rental_late_fee_settings
    FOR EACH ROW WHEN (current_user <> 'umnia_workspace_archive') EXECUTE FUNCTION app.guard_rental_settings_write();
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup}','{"scope":"workspace","tables":["physical_assets","price_versions","rental_contracts","rental_agreed_prices","rental_holds","rental_late_fee_settings","asset_component_rosters","rental_custody","rental_custody_sets","rental_fixed_fee_snapshots","rental_component_receipts","rental_component_receipt_items","rental_damage_assessments","rental_exchanges"]}'::jsonb) WHERE module_id='rental.basic' AND version='0.1.0';
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup}','{"scope":"workspace","tables":["rental_payment_proposals","rental_payments","rental_payment_reversal_proposals","rental_payment_reversals","customer_deposit_adjustments"]}'::jsonb) WHERE module_id='finance.basic' AND version='0.1.0';
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup}','{"scope":"workspace","tables":["inventory_items","inventory_movements"]}'::jsonb) WHERE module_id='inventory.basic' AND version='0.1.0';
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup}','{"scope":"workspace","tables":[]}'::jsonb) WHERE module_id='finance.advanced' AND version='0.1.0';
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup}','{"scope":"workspace","tables":[]}'::jsonb) WHERE module_id='spa.standard' AND version='0.1.0';
INSERT INTO schema_migrations(version) VALUES ('030_workspace_backup') ON CONFLICT DO NOTHING;
