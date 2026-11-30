CREATE TABLE IF NOT EXISTS rental_late_fee_settings (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    revision bigint NOT NULL CHECK (revision > 0),
    method text NOT NULL CHECK (method IN ('fixed', 'asset_percent', 'rent_percent')),
    rate_value integer NOT NULL CHECK (rate_value >= 0),
    set_rule text NOT NULL CHECK (set_rule IN ('cost_share', 'whole_set')),
    rounding_enabled boolean NOT NULL,
    PRIMARY KEY (workspace_id, revision)
);

-- Check the same tenant, permission and exact installed entitlement for the
-- default response (no settings row yet) and for every stored revision.
CREATE OR REPLACE FUNCTION app.can_manage_rental_settings(p_workspace uuid)
RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $access$
    SELECT p_workspace = NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
       AND app.has_permission(p_workspace,
                              NULLIF(current_setting('app.current_subject_id', true), '')::uuid,
                              'manage_business_data')
       AND EXISTS (
           SELECT 1 FROM public.workspaces w
           JOIN public.module_installations i ON i.workspace_id = w.id
           JOIN public.module_entitlements e USING (workspace_id, module_id, version)
           WHERE w.id = p_workspace
             AND w.owner_subject_id = NULLIF(current_setting('app.current_subject_id', true), '')::uuid
             AND i.module_id = 'rental.basic' AND i.status = 'active'
       );
$access$;
REVOKE ALL ON FUNCTION app.can_manage_rental_settings(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.can_manage_rental_settings(uuid) TO umnia_business;

ALTER TABLE rental_late_fee_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE rental_late_fee_settings FORCE ROW LEVEL SECURITY;
DO $policies$
BEGIN
    DROP POLICY IF EXISTS manage_rental_settings ON rental_late_fee_settings;
    CREATE POLICY manage_rental_settings ON rental_late_fee_settings
        USING (app.can_manage_rental_settings(workspace_id))
        WITH CHECK (app.can_manage_rental_settings(workspace_id));
END;
$policies$;

-- Serialize every writer with Rental activation and entitlement changes. The
-- separate access query takes a fresh snapshot after the workspace lock.
CREATE OR REPLACE FUNCTION app.guard_rental_settings_write()
RETURNS trigger LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $guard$
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'rental settings require read committed' USING ERRCODE = '25000';
    END IF;
    PERFORM 1 FROM public.workspaces WHERE id = NEW.workspace_id
        AND app.can_manage_rental_settings(id) FOR UPDATE;
    IF NOT FOUND OR app.can_manage_rental_settings(NEW.workspace_id) IS NOT TRUE THEN
        RAISE EXCEPTION 'rental settings access denied' USING ERRCODE = '42501';
    END IF;
    RETURN NEW;
END;
$guard$;
REVOKE ALL ON FUNCTION app.guard_rental_settings_write() FROM PUBLIC;
CREATE OR REPLACE TRIGGER guard_rental_settings_write BEFORE INSERT ON rental_late_fee_settings
    FOR EACH ROW EXECUTE FUNCTION app.guard_rental_settings_write();

-- Each successful append leaves an audit entry even on a direct runtime insert.
CREATE OR REPLACE FUNCTION app.audit_rental_late_fee_settings()
RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $audit$
BEGIN
    IF NEW.revision > 1 AND NOT EXISTS (
        SELECT 1 FROM public.rental_late_fee_settings
        WHERE workspace_id = NEW.workspace_id AND revision = NEW.revision - 1
    ) THEN
        RAISE EXCEPTION 'previous settings revision is missing' USING ERRCODE = '23514';
    END IF;
    INSERT INTO public.audit_events (workspace_id, actor_subject_id, action, entity_type, entity_id, details)
    VALUES (NEW.workspace_id, current_setting('app.current_subject_id')::uuid,
            'rental_late_fee_settings_saved', 'rental_late_fee_settings', NEW.workspace_id,
            jsonb_build_object('revision', NEW.revision));
    RETURN NULL;
END;
$audit$;
REVOKE ALL ON FUNCTION app.audit_rental_late_fee_settings() FROM PUBLIC;
CREATE OR REPLACE TRIGGER audit_rental_late_fee_settings AFTER INSERT ON rental_late_fee_settings
    FOR EACH ROW EXECUTE FUNCTION app.audit_rental_late_fee_settings();

REVOKE ALL ON rental_late_fee_settings FROM PUBLIC, umnia_business;
GRANT SELECT, INSERT ON rental_late_fee_settings TO umnia_business;

INSERT INTO schema_migrations (version) VALUES ('016_rental_late_fee_settings')
ON CONFLICT (version) DO NOTHING;
