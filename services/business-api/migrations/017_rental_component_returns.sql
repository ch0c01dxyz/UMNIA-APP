ALTER TABLE rental_late_fee_settings ADD COLUMN IF NOT EXISTS courier_date_basis text
    NOT NULL DEFAULT 'received' CHECK (courier_date_basis IN ('received', 'dispatched'));

-- During rollout an older API can still append a revision with the new
-- column omitted. Inherit after guard_rental_settings_write locks the tenant.
ALTER TABLE rental_late_fee_settings ALTER COLUMN courier_date_basis DROP DEFAULT;
CREATE OR REPLACE FUNCTION app.inherit_courier_date_basis() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NEW.courier_date_basis IS NULL THEN
        SELECT courier_date_basis INTO NEW.courier_date_basis FROM public.rental_late_fee_settings
            WHERE workspace_id = NEW.workspace_id ORDER BY revision DESC LIMIT 1;
        NEW.courier_date_basis := coalesce(NEW.courier_date_basis, 'received');
    END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION app.inherit_courier_date_basis() FROM PUBLIC;
CREATE OR REPLACE TRIGGER inherit_courier_date_basis BEFORE INSERT ON rental_late_fee_settings
    FOR EACH ROW EXECUTE FUNCTION app.inherit_courier_date_basis();

-- Revisions are append-only. Pinning the revision copies the roster logically
-- without duplicating its component costs or changing a historical handover.
CREATE TABLE IF NOT EXISTS asset_component_rosters (
    workspace_id uuid NOT NULL,
    asset_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    items jsonb NOT NULL CHECK (jsonb_typeof(items) = 'array' AND jsonb_array_length(items) <= 100),
    PRIMARY KEY (workspace_id, asset_id, revision),
    FOREIGN KEY (workspace_id, asset_id) REFERENCES physical_assets (workspace_id, id)
);
CREATE TABLE IF NOT EXISTS rental_custody_sets (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    asset_id uuid NOT NULL,
    roster_revision bigint NOT NULL,
    courier_date_basis text NOT NULL CHECK (courier_date_basis IN ('received', 'dispatched')),
    PRIMARY KEY (workspace_id, rental_contract_id),
    FOREIGN KEY (workspace_id, rental_contract_id) REFERENCES rental_custody (workspace_id, rental_contract_id),
    FOREIGN KEY (workspace_id, asset_id, roster_revision) REFERENCES asset_component_rosters
);
CREATE TABLE IF NOT EXISTS rental_component_receipts (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    client_request_id text NOT NULL CHECK (client_request_id ~ '^[A-Za-z0-9_.:-]{1,128}$'),
    item_codes text[] NOT NULL CHECK (cardinality(item_codes) BETWEEN 1 AND 100 AND array_ndims(item_codes) = 1),
    method text NOT NULL CHECK (method IN ('pickup', 'shipping')),
    outcome text NOT NULL CHECK (outcome IN ('returned', 'damaged', 'lost')),
    courier_handover_date date CHECK (isfinite(courier_handover_date)),
    recorded_by uuid NOT NULL REFERENCES identity_subjects (id),
    resolved_at timestamptz NOT NULL CHECK (isfinite(resolved_at)),
    received_at timestamptz,
    effective_date date,
    CHECK (method = 'shipping' OR courier_handover_date IS NULL),
    CHECK ((outcome = 'lost' AND received_at IS NULL AND effective_date IS NULL AND method = 'pickup')
        OR (outcome <> 'lost' AND received_at IS NOT NULL AND received_at = resolved_at AND effective_date IS NOT NULL)),
    PRIMARY KEY (workspace_id, rental_contract_id, client_request_id),
    UNIQUE (workspace_id, client_request_id),
    FOREIGN KEY (workspace_id, rental_contract_id) REFERENCES rental_custody_sets
);
CREATE TABLE IF NOT EXISTS rental_component_receipt_items (
    workspace_id uuid NOT NULL,
    rental_contract_id uuid NOT NULL,
    code text NOT NULL,
    client_request_id text NOT NULL,
    PRIMARY KEY (workspace_id, rental_contract_id, code),
    FOREIGN KEY (workspace_id, rental_contract_id, client_request_id) REFERENCES rental_component_receipts
);

-- This trigger owner can copy only the selected courier basis into a new
-- handover. Staff do not gain read access to the owner's settings history.
DO $role$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_custody_snapshot') THEN
        CREATE ROLE umnia_custody_snapshot NOLOGIN;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_custody_snapshot' AND
        (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
        OR EXISTS (SELECT FROM pg_auth_members WHERE roleid = 'umnia_custody_snapshot'::regrole
                    OR member = 'umnia_custody_snapshot'::regrole) THEN
        RAISE EXCEPTION 'unsafe custody snapshot role';
    END IF;
END;
$role$;

CREATE OR REPLACE FUNCTION app.component_permission(ws uuid, permission text)
RETURNS boolean LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
    SELECT ws = nullif(current_setting('app.current_workspace_id', true), '')::uuid
       AND app.has_permission(ws, nullif(current_setting('app.current_subject_id', true), '')::uuid, permission)
$$;
REVOKE ALL ON FUNCTION app.component_permission(uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.component_permission(uuid,text) TO umnia_business, umnia_custody_snapshot;
GRANT USAGE ON SCHEMA app, public TO umnia_custody_snapshot;
GRANT EXECUTE ON FUNCTION app.has_permission(uuid,uuid,text), app.is_member(uuid,uuid) TO umnia_custody_snapshot;
GRANT SELECT (id, owner_subject_id), UPDATE (id) ON workspaces TO umnia_custody_snapshot;
GRANT SELECT (workspace_id, revision, courier_date_basis) ON rental_late_fee_settings TO umnia_custody_snapshot;
GRANT SELECT ON asset_component_rosters TO umnia_custody_snapshot;
GRANT INSERT ON rental_custody_sets TO umnia_custody_snapshot;

DO $policies$
DECLARE
    rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['asset_component_rosters', 'rental_custody_sets',
                                'rental_component_receipts', 'rental_component_receipt_items'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', rel);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', rel);
        EXECUTE format('DROP POLICY IF EXISTS component_read ON %I', rel);
        EXECUTE format('CREATE POLICY component_read ON %I FOR SELECT USING
            (app.component_permission(workspace_id, ''view_workspace''))', rel);
    END LOOP;
    ALTER POLICY manage_rental_settings ON rental_late_fee_settings TO umnia_business;
    DROP POLICY IF EXISTS handover_setting ON rental_late_fee_settings;
    CREATE POLICY handover_setting ON rental_late_fee_settings FOR SELECT TO umnia_custody_snapshot
        USING (app.component_permission(workspace_id, 'manage_business_data'));
    DROP POLICY IF EXISTS pin_handover_set ON rental_custody_sets;
    CREATE POLICY pin_handover_set ON rental_custody_sets FOR INSERT TO umnia_custody_snapshot
        WITH CHECK (app.component_permission(workspace_id, 'manage_business_data'));
    DROP POLICY IF EXISTS append_roster ON asset_component_rosters;
    CREATE POLICY append_roster ON asset_component_rosters FOR INSERT TO umnia_business WITH CHECK (
        app.component_permission(workspace_id, 'manage_business_data') AND app.component_permission(workspace_id, 'view_workspace')
        AND EXISTS (SELECT FROM module_installations i JOIN module_entitlements e USING (workspace_id, module_id, version)
                    WHERE i.workspace_id = asset_component_rosters.workspace_id AND i.module_id = 'rental.basic' AND i.status = 'active')
    );
    DROP POLICY IF EXISTS receive_components ON rental_component_receipts;
    CREATE POLICY receive_components ON rental_component_receipts FOR INSERT TO umnia_business WITH CHECK (
        app.component_permission(workspace_id, 'manage_business_data') AND app.component_permission(workspace_id, 'view_workspace')
        AND recorded_by = nullif(current_setting('app.current_subject_id', true), '')::uuid
    );
    DROP POLICY IF EXISTS expand_component_receipt ON rental_component_receipt_items;
    CREATE POLICY expand_component_receipt ON rental_component_receipt_items FOR INSERT TO umnia_business WITH CHECK (
        app.component_permission(workspace_id, 'manage_business_data')
        AND EXISTS (SELECT FROM rental_component_receipts r
                    WHERE (r.workspace_id, r.rental_contract_id, r.client_request_id) =
                          (rental_component_receipt_items.workspace_id, rental_component_receipt_items.rental_contract_id,
                           rental_component_receipt_items.client_request_id)
                      AND rental_component_receipt_items.code = ANY(r.item_codes))
    );
END;
$policies$;
REVOKE ALL ON asset_component_rosters, rental_custody_sets, rental_component_receipts,
    rental_component_receipt_items FROM PUBLIC, umnia_business;
GRANT SELECT ON rental_custody_sets TO umnia_business;
GRANT SELECT, INSERT ON asset_component_rosters, rental_component_receipts, rental_component_receipt_items TO umnia_business;

CREATE OR REPLACE FUNCTION app.lock_component_workspace(ws uuid) RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'component writes require read committed' USING ERRCODE = '25000';
    END IF;
    PERFORM 1 FROM public.workspaces WHERE id = ws FOR UPDATE;
    IF NOT FOUND OR app.component_permission(ws, 'manage_business_data') IS NOT TRUE
                 OR app.component_permission(ws, 'view_workspace') IS NOT TRUE THEN
        RAISE EXCEPTION 'component write denied' USING ERRCODE = '42501';
    END IF;
END;
$$;
REVOKE ALL ON FUNCTION app.lock_component_workspace(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.lock_component_workspace(uuid) TO umnia_business, umnia_custody_snapshot;

CREATE OR REPLACE FUNCTION app.guard_component_roster() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    latest bigint;
BEGIN
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    IF NOT EXISTS (SELECT FROM public.module_installations i JOIN public.module_entitlements e USING (workspace_id,module_id,version)
                   WHERE i.workspace_id = NEW.workspace_id AND i.module_id = 'rental.basic' AND i.status = 'active') THEN
        RAISE EXCEPTION 'rental access required' USING ERRCODE = '42501';
    END IF;
    SELECT max(revision) INTO latest FROM public.asset_component_rosters
        WHERE workspace_id = NEW.workspace_id AND asset_id = NEW.asset_id;
    IF NEW.revision <> coalesce(latest, 0) + 1 THEN
        RAISE EXCEPTION 'component roster revision mismatch' USING ERRCODE = '23514';
    END IF;
    IF EXISTS (SELECT FROM jsonb_array_elements(NEW.items) i
               WHERE jsonb_typeof(i) <> 'object' OR NOT (i ?& ARRAY['code','name','asset_cost_idr'])
                  OR i - ARRAY['code','name','asset_cost_idr'] <> '{}'::jsonb
                  OR jsonb_typeof(i->'code') <> 'string' OR (i->>'code') !~ '^[A-Za-z0-9_.-]{1,64}$'
                  OR jsonb_typeof(i->'name') <> 'string' OR length(i->>'name') > 120 OR (i->>'name') !~ '[^[:space:]]'
                  OR jsonb_typeof(i->'asset_cost_idr') <> 'number' OR (i->>'asset_cost_idr') !~ '^[0-9]{1,16}$'
                  OR (i->>'asset_cost_idr')::numeric > 9007199254740991)
       OR EXISTS (SELECT FROM jsonb_array_elements(NEW.items) i GROUP BY i->>'code' HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'invalid roster component' USING ERRCODE = '23514';
    END IF;
    INSERT INTO public.audit_events (workspace_id, actor_subject_id, action, entity_type, entity_id, details)
        VALUES (NEW.workspace_id, current_setting('app.current_subject_id')::uuid, 'asset_components_saved',
                'physical_asset', NEW.asset_id, jsonb_build_object('revision', NEW.revision));
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION app.guard_component_roster() FROM PUBLIC;
CREATE OR REPLACE TRIGGER guard_component_roster BEFORE INSERT ON asset_component_rosters
    FOR EACH ROW EXECUTE FUNCTION app.guard_component_roster();

CREATE OR REPLACE FUNCTION app.pin_custody_components() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    roster public.asset_component_rosters%ROWTYPE;
    basis text;
BEGIN
    -- Bootstrap imports of historical custody have no tenant context or component history.
    IF nullif(current_setting('app.current_workspace_id', true), '') IS NULL THEN RETURN NULL; END IF;
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    SELECT * INTO roster FROM public.asset_component_rosters
        WHERE workspace_id = NEW.workspace_id AND asset_id = NEW.asset_id ORDER BY revision DESC LIMIT 1;
    IF FOUND AND jsonb_array_length(roster.items) > 0 THEN
        SELECT courier_date_basis INTO basis FROM public.rental_late_fee_settings
            WHERE workspace_id = NEW.workspace_id ORDER BY revision DESC LIMIT 1;
        INSERT INTO public.rental_custody_sets (workspace_id, rental_contract_id, asset_id, roster_revision, courier_date_basis)
            VALUES (NEW.workspace_id, NEW.rental_contract_id, NEW.asset_id, roster.revision, coalesce(basis, 'received'));
    END IF;
    RETURN NULL;
END;
$$;
GRANT CREATE ON SCHEMA app TO umnia_custody_snapshot;
ALTER FUNCTION app.pin_custody_components() OWNER TO umnia_custody_snapshot;
REVOKE CREATE ON SCHEMA app FROM umnia_custody_snapshot;
REVOKE ALL ON FUNCTION app.pin_custody_components() FROM PUBLIC;
CREATE OR REPLACE TRIGGER pin_custody_components AFTER INSERT ON rental_custody
    FOR EACH ROW EXECUTE FUNCTION app.pin_custody_components();

CREATE OR REPLACE FUNCTION app.record_component_receipt() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    custody_id uuid;
    handed_out timestamptz;
    roster jsonb;
    basis text;
    local_day date := (NEW.resolved_at AT TIME ZONE 'Asia/Jakarta')::date;
BEGIN
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    SELECT c.id, c.handed_out_at, r.items, s.courier_date_basis INTO custody_id, handed_out, roster, basis
        FROM public.rental_custody c JOIN public.rental_custody_sets s USING (workspace_id,rental_contract_id)
        JOIN public.asset_component_rosters r ON (r.workspace_id,r.asset_id,r.revision) =
                                                 (s.workspace_id,s.asset_id,s.roster_revision)
        WHERE c.workspace_id = NEW.workspace_id AND c.rental_contract_id = NEW.rental_contract_id AND c.status = 'out';
    IF NOT FOUND OR NEW.resolved_at < greatest(handed_out, transaction_timestamp()) OR NEW.resolved_at > clock_timestamp() THEN
        RAISE EXCEPTION 'invalid component receipt time or closed custody' USING ERRCODE = '23514';
    END IF;
    IF NEW.courier_handover_date NOT BETWEEN (handed_out AT TIME ZONE 'Asia/Jakarta')::date AND local_day
       OR NEW.effective_date IS DISTINCT FROM (CASE
           WHEN NEW.outcome = 'lost' THEN NULL::date
           WHEN NEW.method = 'shipping' AND basis = 'dispatched' THEN NEW.courier_handover_date
           ELSE local_day END) THEN
        RAISE EXCEPTION 'invalid effective return date' USING ERRCODE = '23514';
    END IF;
    IF EXISTS (SELECT FROM unnest(NEW.item_codes) code
               WHERE NOT EXISTS (SELECT FROM jsonb_array_elements(roster) i WHERE i->>'code' = code)) THEN
        RAISE EXCEPTION 'component outside handover roster' USING ERRCODE = '23514';
    END IF;
    INSERT INTO public.rental_component_receipt_items (workspace_id,rental_contract_id,code,client_request_id)
        SELECT NEW.workspace_id, NEW.rental_contract_id, code, NEW.client_request_id FROM unnest(NEW.item_codes) code;
    INSERT INTO public.audit_events (workspace_id,actor_subject_id,action,entity_type,entity_id,details)
        VALUES (NEW.workspace_id, NEW.recorded_by, 'rental_component_receipt_recorded', 'rental_custody', custody_id,
                jsonb_build_object('request_id', NEW.client_request_id, 'outcome', NEW.outcome, 'item_count', cardinality(NEW.item_codes)));
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION app.record_component_receipt() FROM PUBLIC;
CREATE OR REPLACE TRIGGER record_component_receipt AFTER INSERT ON rental_component_receipts
    FOR EACH ROW EXECUTE FUNCTION app.record_component_receipt();

-- A parent can only close after every component has a receipt. Legacy units
-- have no snapshot; their original single-return transition stays available.
CREATE OR REPLACE FUNCTION app.component_set_status(ws uuid, draft uuid) RETURNS text
LANGUAGE sql STABLE SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN count(i.code) < jsonb_array_length(r.items) THEN 'out'
                WHEN bool_or(h.outcome = 'lost') THEN 'lost'
                WHEN bool_or(h.outcome = 'damaged') THEN 'damaged' ELSE 'returned' END
    FROM public.rental_custody_sets s
    JOIN public.asset_component_rosters r ON (r.workspace_id,r.asset_id,r.revision) = (s.workspace_id,s.asset_id,s.roster_revision)
    LEFT JOIN public.rental_component_receipt_items i ON (i.workspace_id,i.rental_contract_id) = (s.workspace_id,s.rental_contract_id)
    LEFT JOIN public.rental_component_receipts h ON (h.workspace_id,h.rental_contract_id,h.client_request_id) =
                                                    (i.workspace_id,i.rental_contract_id,i.client_request_id)
    WHERE s.workspace_id = ws AND s.rental_contract_id = draft GROUP BY r.items
$$;
REVOKE ALL ON FUNCTION app.component_set_status(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.component_set_status(uuid,uuid) TO umnia_business;

CREATE OR REPLACE FUNCTION app.check_component_closure() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    expected text;
    actual text;
BEGIN
    IF current_user = 'umnia_business'
       AND app.component_permission(NEW.workspace_id, 'view_workspace') IS NOT TRUE THEN
        RAISE EXCEPTION 'missing tenant context for component closure' USING ERRCODE = '42501';
    END IF;
    expected := app.component_set_status(NEW.workspace_id, NEW.rental_contract_id);
    IF expected IS NOT NULL THEN
        SELECT status INTO actual FROM public.rental_custody
            WHERE workspace_id = NEW.workspace_id AND rental_contract_id = NEW.rental_contract_id;
        IF expected IS DISTINCT FROM actual THEN
            RAISE EXCEPTION 'custody and component outcomes do not match' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NULL;
END;
$$;
REVOKE ALL ON FUNCTION app.check_component_closure() FROM PUBLIC;
DO $triggers$
BEGIN
    DROP TRIGGER IF EXISTS check_custody_components ON rental_custody;
    CREATE CONSTRAINT TRIGGER check_custody_components AFTER UPDATE OF status ON rental_custody
        DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION app.check_component_closure();
    DROP TRIGGER IF EXISTS check_receipt_closure ON rental_component_receipts;
    CREATE CONSTRAINT TRIGGER check_receipt_closure AFTER INSERT ON rental_component_receipts
        DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION app.check_component_closure();
END;
$triggers$;

INSERT INTO schema_migrations (version) VALUES ('017_rental_component_returns') ON CONFLICT DO NOTHING;
