CREATE TABLE IF NOT EXISTS inventory_items (
    workspace_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    unit text NOT NULL,
    PRIMARY KEY (workspace_id, catalog_item_id),
    UNIQUE (workspace_id, catalog_item_id, unit),
    FOREIGN KEY (workspace_id, catalog_item_id) REFERENCES catalog_items (workspace_id, id)
);

CREATE TABLE IF NOT EXISTS inventory_movements (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    catalog_item_id uuid NOT NULL,
    unit text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('receipt', 'issue', 'reversal')),
    delta bigint NOT NULL CHECK (delta <> 0 AND delta >= -9223372036854775807),
    source_reference text NOT NULL CHECK (char_length(btrim(source_reference)) BETWEEN 1 AND 200),
    reason text,
    reverses_id uuid,
    client_request_id uuid NOT NULL,
    recorded_by uuid NOT NULL REFERENCES identity_subjects (id),
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((kind = 'receipt' AND delta > 0 AND reverses_id IS NULL AND reason IS NULL)
        OR (kind = 'issue' AND delta < 0 AND reverses_id IS NULL AND reason IS NULL)
        OR (kind = 'reversal' AND reverses_id IS NOT NULL AND reason IS NOT NULL
                              AND char_length(btrim(reason)) BETWEEN 1 AND 500)),
    UNIQUE (workspace_id, client_request_id),
    UNIQUE (workspace_id, catalog_item_id, id),
    UNIQUE (workspace_id, reverses_id),
    FOREIGN KEY (workspace_id, catalog_item_id, unit) REFERENCES inventory_items (workspace_id, catalog_item_id, unit),
    FOREIGN KEY (workspace_id, catalog_item_id, reverses_id) REFERENCES inventory_movements (workspace_id, catalog_item_id, id)
);
CREATE INDEX IF NOT EXISTS inventory_movements_history_idx
    ON inventory_movements (workspace_id, recorded_at DESC, id DESC);

ALTER TABLE inventory_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE inventory_items FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;

DO $policies$
BEGIN
    DROP POLICY IF EXISTS inventory_items_read ON inventory_items;
    CREATE POLICY inventory_items_read ON inventory_items FOR SELECT USING (
        workspace_id = NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
        AND app.has_permission(workspace_id, NULLIF(current_setting('app.current_subject_id', true), '')::uuid, 'view_workspace')
    );
    DROP POLICY IF EXISTS inventory_items_post ON inventory_items;
    CREATE POLICY inventory_items_post ON inventory_items FOR INSERT WITH CHECK (
        workspace_id = NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
        AND app.has_permission(workspace_id, NULLIF(current_setting('app.current_subject_id', true), '')::uuid, 'manage_business_data')
    );
    DROP POLICY IF EXISTS inventory_movements_read ON inventory_movements;
    CREATE POLICY inventory_movements_read ON inventory_movements FOR SELECT USING (
        workspace_id = NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
        AND app.has_permission(workspace_id, NULLIF(current_setting('app.current_subject_id', true), '')::uuid, 'view_workspace')
    );
    DROP POLICY IF EXISTS inventory_movements_post ON inventory_movements;
    CREATE POLICY inventory_movements_post ON inventory_movements FOR INSERT WITH CHECK (
        workspace_id = NULLIF(current_setting('app.current_workspace_id', true), '')::uuid
        AND recorded_by = NULLIF(current_setting('app.current_subject_id', true), '')::uuid
        AND app.has_permission(workspace_id, recorded_by, 'view_workspace')
        AND CASE WHEN kind = 'reversal' THEN EXISTS (
            SELECT 1 FROM workspaces w WHERE w.id = inventory_movements.workspace_id AND w.owner_subject_id = inventory_movements.recorded_by
        ) ELSE app.has_permission(workspace_id, recorded_by, 'manage_business_data') END
    );
END;
$policies$;

REVOKE INSERT ON inventory_items, inventory_movements FROM umnia_business;
GRANT SELECT ON inventory_items, inventory_movements TO umnia_business;

-- The same workspace lock guards classification even for a direct INSERT.
CREATE OR REPLACE FUNCTION app.guard_stock_tracking()
RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $guard$
BEGIN
    -- The classification query must observe commits made while waiting on the workspace lock.
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'tracking classification requires read committed' USING ERRCODE = '25000';
    END IF;
    PERFORM 1 FROM public.workspaces WHERE id = NEW.workspace_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'workspace cannot be locked' USING ERRCODE = '42501';
    END IF;
    IF (TG_TABLE_NAME = 'inventory_items' AND EXISTS (
          SELECT 1 FROM public.physical_assets WHERE workspace_id = NEW.workspace_id AND catalog_item_id = NEW.catalog_item_id
        )) OR (TG_TABLE_NAME = 'physical_assets' AND EXISTS (
          SELECT 1 FROM public.inventory_items WHERE workspace_id = NEW.workspace_id AND catalog_item_id = NEW.catalog_item_id
        )) THEN
        RAISE EXCEPTION 'item cannot use both stock tracking modes'
            USING ERRCODE = '23514', CONSTRAINT = 'inventory_tracking_exclusive';
    END IF;
    RETURN NEW;
END;
$guard$;
CREATE OR REPLACE TRIGGER inventory_items_tracking BEFORE INSERT ON inventory_items
    FOR EACH ROW EXECUTE FUNCTION app.guard_stock_tracking();
CREATE OR REPLACE TRIGGER physical_assets_tracking BEFORE INSERT ON physical_assets
    FOR EACH ROW EXECUTE FUNCTION app.guard_stock_tracking();

INSERT INTO module_registry (module_id, version, manifest)
VALUES ('inventory.basic', '0.1.0', $manifest$
{
  "schema_version": "0.4",
  "id": "inventory.basic",
  "version": "0.1.0",
  "family": "inventory",
  "edition": "basic",
  "exclusive_group": "inventory-edition",
  "display": {
    "name_id": "Stok Sederhana",
    "description_id": "Catat barang masuk, barang keluar, dan saldo stok"
  },
  "provides": [
    "inventory.stock.read"
  ],
  "requires": [
    {
      "capability": "catalog.item.read"
    }
  ],
  "conflicts": [],
  "data_ownership": {
    "schemas": [
      "inventory"
    ],
    "downgrade_strategy": "retain_read_only"
  },
  "simulation_dataset": {
    "required": true,
    "schema_id": "inventory-basic-simulation-v1",
    "validation_profile": "inventory-basic-rules",
    "refresh_policy": "on_module_change_and_scheduled"
  },
  "security": {
    "risk_class": "medium",
    "needs_approval_for_mutations": false
  },
  "ui": {
    "primary_nav": "Stok"
  },
  "events": [
    "inventory.movement.posted"
  ]
}
$manifest$::jsonb)
ON CONFLICT (module_id, version) DO NOTHING;

DO $grant$
BEGIN
    EXECUTE 'GRANT CREATE ON SCHEMA app TO umnia_grant_exec';
    EXECUTE $function$
CREATE OR REPLACE FUNCTION app.grant_inventory_entitlement(p_workspace_id uuid, p_module_id text, p_version text, p_reason text)
RETURNS TABLE(result text, workspace_id uuid, module_id text, version text, granted_by text, granted_at timestamptz, audit_present boolean)
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $body$
DECLARE
    existing public.module_entitlements%ROWTYPE;
    matched_audit boolean;
    now_at timestamptz;
    reason_text text := btrim(p_reason);
    actor text := session_user;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM public.schema_migrations WHERE schema_migrations.version = '015_inventory_basic')
       OR NOT pg_has_role(session_user, 'umnia_operator', 'member') THEN
        RAISE EXCEPTION 'not_ready: inventory operator schema or capability unavailable' USING ERRCODE = 'U14NR';
    END IF;
    IF p_workspace_id IS NULL OR p_module_id IS DISTINCT FROM 'inventory.basic'
       OR p_version IS DISTINCT FROM '0.1.0' OR reason_text IS NULL
       OR char_length(reason_text) NOT BETWEEN 1 AND 500 THEN
        RAISE EXCEPTION 'invalid: inventory grant input' USING ERRCODE = 'U14IV';
    END IF;
    PERFORM 1 FROM public.workspaces WHERE id = p_workspace_id FOR UPDATE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'not_found: workspace' USING ERRCODE = 'U14NF';
    END IF;
    SELECT e.* INTO existing FROM public.module_entitlements e
        WHERE e.workspace_id = p_workspace_id AND e.module_id = p_module_id;
    IF FOUND THEN
        IF existing.version <> p_version THEN
            RAISE EXCEPTION 'conflict: different version already granted' USING ERRCODE = 'U14CF';
        END IF;
        SELECT EXISTS (
            SELECT 1 FROM public.operator_audit_events a
            WHERE a.workspace_id = p_workspace_id AND a.module_id = p_module_id AND a.version = p_version
              AND a.action = 'entitlement_granted' AND 'operator:' || a.operator_id = existing.granted_by
              AND a.source = existing.source AND a.reason = existing.reason AND a.created_at = existing.granted_at
        ) INTO matched_audit;
        RETURN QUERY SELECT (CASE WHEN matched_audit THEN 'already_granted' ELSE 'legacy_existing' END),
            p_workspace_id, p_module_id, p_version, existing.granted_by, existing.granted_at, matched_audit;
        RETURN;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM public.module_registry r WHERE r.module_id = p_module_id AND r.version = p_version) THEN
        RAISE EXCEPTION 'not_found: catalog tuple missing' USING ERRCODE = 'U14NF';
    END IF;
    now_at := clock_timestamp();
    INSERT INTO public.module_entitlements (workspace_id, module_id, version, granted_at, granted_by, source, reason)
        VALUES (p_workspace_id, p_module_id, p_version, now_at, 'operator:' || actor, 'operator-cli', reason_text);
    INSERT INTO public.operator_audit_events (workspace_id, module_id, version, operator_id, action, source, reason, result, created_at)
        VALUES (p_workspace_id, p_module_id, p_version, actor, 'entitlement_granted', 'operator-cli', reason_text, 'granted', now_at);
    RETURN QUERY SELECT 'granted'::text, p_workspace_id, p_module_id, p_version, 'operator:' || actor, now_at, true;
END;
$body$;
    $function$;
    EXECUTE 'ALTER FUNCTION app.grant_inventory_entitlement(uuid, text, text, text) OWNER TO umnia_grant_exec';
    EXECUTE 'REVOKE ALL ON FUNCTION app.grant_inventory_entitlement(uuid, text, text, text) FROM PUBLIC';
    EXECUTE 'GRANT EXECUTE ON FUNCTION app.grant_inventory_entitlement(uuid, text, text, text) TO umnia_operator';
    EXECUTE 'REVOKE CREATE ON SCHEMA app FROM umnia_grant_exec';
END;
$grant$;

-- Dedicated function owner. Tenant policies also apply inside the function.
DO $role$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_stock_writer') THEN
        CREATE ROLE umnia_stock_writer NOLOGIN;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_stock_writer' AND
        (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
        OR EXISTS (SELECT FROM pg_auth_members WHERE roleid = 'umnia_stock_writer'::regrole
                   OR member = 'umnia_stock_writer'::regrole) THEN
        RAISE EXCEPTION 'unsafe stock writer role';
    END IF;
END;
$role$;
GRANT USAGE ON SCHEMA public, app TO umnia_stock_writer;
GRANT EXECUTE ON FUNCTION app.is_member(uuid,uuid), app.has_permission(uuid,uuid,text) TO umnia_stock_writer;
GRANT SELECT ON public.catalog_items, public.physical_assets, public.module_installations,
    public.module_entitlements, public.module_registry TO umnia_stock_writer;
GRANT SELECT (id, owner_subject_id), UPDATE (id) ON public.workspaces TO umnia_stock_writer;
GRANT SELECT, INSERT ON public.inventory_items, public.inventory_movements TO umnia_stock_writer;
GRANT INSERT ON public.audit_events TO umnia_stock_writer;

CREATE OR REPLACE FUNCTION app.post_inventory(p_item uuid, p_kind text, p_quantity bigint,
    p_reference text, p_original uuid, p_reason text, p_key uuid)
RETURNS public.inventory_movements LANGUAGE plpgsql VOLATILE SECURITY DEFINER
SET search_path = pg_catalog, pg_temp AS $post$
DECLARE
    ws uuid := nullif(current_setting('app.current_workspace_id', true), '')::uuid;
    actor uuid := nullif(current_setting('app.current_subject_id', true), '')::uuid;
    owner_id uuid;
    unit_name text;
    item_status text;
    amount bigint;
    balance numeric;
    movement public.inventory_movements%ROWTYPE;
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'stock posting requires read committed';
    END IF;
    SELECT owner_subject_id INTO owner_id FROM public.workspaces WHERE id = ws FOR UPDATE;
    IF NOT FOUND OR actor IS NULL OR NOT app.has_permission(ws, actor, 'view_workspace')
        OR (p_kind = 'reversal' AND actor <> owner_id)
        OR (p_kind <> 'reversal' AND NOT app.has_permission(ws, actor, 'manage_business_data'))
        OR NOT EXISTS (SELECT FROM public.module_installations i
            JOIN public.module_entitlements e USING (workspace_id,module_id,version)
            JOIN public.module_registry r USING (module_id,version)
            WHERE i.workspace_id = ws AND i.module_id = 'inventory.basic'
              AND i.version = '0.1.0' AND i.status = 'active') THEN
        RAISE EXCEPTION 'tidak punya akses untuk mencatat mutasi stok' USING ERRCODE = 'U15AC';
    END IF;
    IF p_key IS NULL OR p_item IS NULL OR p_reference IS NULL OR char_length(btrim(p_reference)) NOT BETWEEN 1 AND 200
        OR p_kind IS NULL OR p_kind NOT IN ('receipt','issue','reversal')
        OR (p_kind <> 'reversal' AND (p_quantity IS NULL OR p_quantity <= 0 OR p_original IS NOT NULL OR p_reason IS NOT NULL))
        OR (p_kind = 'reversal' AND (p_quantity IS NOT NULL OR p_original IS NULL OR p_reason IS NULL
            OR char_length(btrim(p_reason)) NOT BETWEEN 1 AND 500)) THEN
        RAISE EXCEPTION 'data mutasi tidak valid' USING ERRCODE = 'U15IV';
    END IF;
    SELECT unit, status INTO unit_name, item_status FROM public.catalog_items WHERE workspace_id = ws AND id = p_item;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'barang tidak ditemukan' USING ERRCODE = 'U15NF';
    END IF;
    IF item_status <> 'active' AND p_kind <> 'reversal' THEN
        RAISE EXCEPTION 'barang tidak aktif' USING ERRCODE = 'U15CF';
    END IF;
    IF p_kind = 'receipt' THEN
        INSERT INTO public.inventory_items (workspace_id,catalog_item_id,unit) VALUES (ws,p_item,unit_name)
            ON CONFLICT (workspace_id,catalog_item_id) DO NOTHING;
    END IF;
    SELECT unit INTO unit_name FROM public.inventory_items WHERE workspace_id = ws AND catalog_item_id = p_item;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'barang belum terdaftar sebagai stok' USING ERRCODE = 'U15CF';
    END IF;
    IF p_kind = 'reversal' THEN
        SELECT -m.delta INTO amount FROM public.inventory_movements m WHERE m.workspace_id = ws
            AND m.catalog_item_id = p_item AND m.id = p_original AND m.kind IN ('receipt','issue')
            AND NOT EXISTS (SELECT FROM public.inventory_movements r WHERE r.workspace_id = ws AND r.reverses_id = m.id);
        IF NOT FOUND THEN
            RAISE EXCEPTION 'mutasi asal tidak dapat dibalik' USING ERRCODE = 'U15CF';
        END IF;
    ELSE
        amount := CASE WHEN p_kind = 'issue' THEN -p_quantity ELSE p_quantity END;
    END IF;
    SELECT coalesce(sum(delta),0) INTO balance FROM public.inventory_movements
        WHERE workspace_id = ws AND catalog_item_id = p_item;
    IF balance + amount NOT BETWEEN 0 AND 9223372036854775807 THEN
        RAISE EXCEPTION 'mutasi melebihi batas saldo stok' USING ERRCODE = 'U15CF';
    END IF;
    INSERT INTO public.inventory_movements (workspace_id,catalog_item_id,unit,kind,delta,source_reference,
        reverses_id,reason,client_request_id,recorded_by)
        VALUES (ws,p_item,unit_name,p_kind,amount,p_reference,p_original,p_reason,p_key,actor) RETURNING * INTO movement;
    INSERT INTO public.audit_events (workspace_id,actor_subject_id,action,entity_type,entity_id)
        VALUES (ws,actor,'inventory_movement_posted','inventory_movement',movement.id);
    RETURN movement;
END;
$post$;
GRANT CREATE ON SCHEMA app TO umnia_stock_writer;
ALTER FUNCTION app.post_inventory(uuid,text,bigint,text,uuid,text,uuid) OWNER TO umnia_stock_writer;
REVOKE CREATE ON SCHEMA app FROM umnia_stock_writer;
REVOKE ALL ON FUNCTION app.post_inventory(uuid,text,bigint,text,uuid,text,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.post_inventory(uuid,text,bigint,text,uuid,text,uuid) TO umnia_business;

INSERT INTO schema_migrations (version) VALUES ('015_inventory_basic') ON CONFLICT (version) DO NOTHING;
