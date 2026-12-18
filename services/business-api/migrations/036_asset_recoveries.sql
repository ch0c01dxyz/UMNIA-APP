-- One inspection per incident. Replaying an archive inserts history only.
CREATE TABLE IF NOT EXISTS asset_recoveries (
    workspace_id uuid NOT NULL,
    asset_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    previous_condition text NOT NULL CHECK(previous_condition IN ('damaged','lost')),
    note text NOT NULL CHECK(length(btrim(note)) BETWEEN 1 AND 500),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(workspace_id,rental_contract_id),
    FOREIGN KEY(workspace_id,asset_id) REFERENCES physical_assets(workspace_id,id),
    FOREIGN KEY(workspace_id,rental_contract_id) REFERENCES rental_custody(workspace_id,rental_contract_id)
);
CREATE INDEX IF NOT EXISTS custody_asset_incidents ON rental_custody(workspace_id,asset_id,resolved_at DESC,rental_contract_id)
    WHERE status IN ('damaged','lost');
ALTER TABLE asset_recoveries ENABLE ROW LEVEL SECURITY;
ALTER TABLE asset_recoveries FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS recovery_read ON asset_recoveries;
CREATE POLICY recovery_read ON asset_recoveries FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));
DROP POLICY IF EXISTS recovery_insert ON asset_recoveries;
CREATE POLICY recovery_insert ON asset_recoveries FOR INSERT TO umnia_business WITH CHECK (
    app.can_manage_rental_settings(workspace_id) AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
GRANT SELECT,INSERT(workspace_id,asset_id,rental_contract_id,previous_condition,note,recorded_by) ON asset_recoveries TO umnia_business;
GRANT SELECT,INSERT ON asset_recoveries TO umnia_workspace_archive;
DROP POLICY IF EXISTS archive_owner ON asset_recoveries;
CREATE POLICY archive_owner ON asset_recoveries TO umnia_workspace_archive
    USING (app.is_workspace_owner(workspace_id)) WITH CHECK (app.is_workspace_owner(workspace_id));

-- Runtime UPDATE grants still cannot move a damaged/lost unit to ready.
GRANT SELECT(workspace_id,id,condition,updated_at), UPDATE(condition,updated_at) ON physical_assets TO umnia_custody_snapshot;
GRANT SELECT(workspace_id,asset_id,rental_contract_id,status,resolved_at) ON rental_custody TO umnia_custody_snapshot;
DROP POLICY IF EXISTS inspected_asset ON physical_assets;
CREATE POLICY inspected_asset ON physical_assets FOR UPDATE TO umnia_custody_snapshot
    USING (app.component_permission(workspace_id,'manage_business_data') AND condition IN ('damaged','lost'))
    WITH CHECK (app.component_permission(workspace_id,'manage_business_data') AND condition='ready');

CREATE OR REPLACE FUNCTION app.apply_asset_recovery() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    UPDATE public.physical_assets a SET condition='ready',updated_at=NEW.recorded_at
    WHERE a.workspace_id=NEW.workspace_id AND a.id=NEW.asset_id AND a.condition=NEW.previous_condition
      AND EXISTS (SELECT FROM public.rental_custody c WHERE c.workspace_id=a.workspace_id AND c.asset_id=a.id
          AND c.rental_contract_id=NEW.rental_contract_id AND c.status=a.condition AND c.resolved_at=a.updated_at)
      AND NOT EXISTS (SELECT FROM public.rental_custody c WHERE c.workspace_id=a.workspace_id AND c.asset_id=a.id AND c.status='out');
    IF NOT FOUND THEN RAISE EXCEPTION 'stale inspection' USING ERRCODE='P0001'; END IF;
    RETURN NULL;
END $$;
GRANT CREATE ON SCHEMA app TO umnia_custody_snapshot;
ALTER FUNCTION app.apply_asset_recovery() OWNER TO umnia_custody_snapshot;
REVOKE CREATE ON SCHEMA app FROM umnia_custody_snapshot;
REVOKE ALL ON FUNCTION app.apply_asset_recovery() FROM PUBLIC;
CREATE OR REPLACE TRIGGER inspect_asset AFTER INSERT ON asset_recoveries
    FOR EACH ROW WHEN (current_user='umnia_business') EXECUTE FUNCTION app.apply_asset_recovery();
UPDATE module_registry SET manifest=jsonb_set(manifest,'{backup,tables}',
    (manifest#>'{backup,tables}') || '["asset_recoveries"]'::jsonb)
    WHERE module_id='rental.basic' AND version='0.1.0' AND NOT (manifest#>'{backup,tables}') ? 'asset_recoveries';
DO $$
BEGIN
    IF to_regprocedure('umnia_management.check_write()') IS NOT NULL THEN
        CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON asset_recoveries
            FOR EACH ROW WHEN (current_user IN ('umnia_business','umnia_workspace_archive'))
            EXECUTE FUNCTION umnia_management.check_write('rental.basic');
    END IF;
END $$;
INSERT INTO schema_migrations(version) VALUES ('036_asset_recoveries') ON CONFLICT DO NOTHING;
