-- Optional business-side installation. Run with psql -X -v ON_ERROR_STOP=1 -1
-- after business migrations (also after replay/restore), as the bootstrap owner.
-- Provision a dedicated LOGIN umnia_broker_<site> separately. Its only membership
-- must be umnia_management. Never grant this to the business or Admin runtime.
SET LOCAL search_path = pg_catalog, pg_temp;

DO $roles$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_management') THEN
        CREATE ROLE umnia_management NOLOGIN;
    END IF;
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_management_exec') THEN
        CREATE ROLE umnia_management_exec NOLOGIN;
    END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname IN ('umnia_management','umnia_management_exec')
        AND (rolcanlogin OR rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
    OR EXISTS (SELECT FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.member
        WHERE r.rolname IN ('umnia_management','umnia_management_exec')
        OR m.roleid='umnia_management_exec'::regrole
        OR (m.roleid='umnia_management'::regrole AND
            (r.rolname !~ '^umnia_broker_[a-z0-9_]+$' OR m.admin_option)))
    OR EXISTS (SELECT FROM pg_namespace WHERE nspname='umnia_management'
        AND nspowner<>current_user::regrole) THEN
        RAISE EXCEPTION 'unsafe management role or schema';
    END IF;
END
$roles$;

CREATE SCHEMA IF NOT EXISTS umnia_management;
REVOKE ALL ON SCHEMA umnia_management FROM PUBLIC;
GRANT USAGE ON SCHEMA umnia_management TO umnia_management, umnia_management_exec,
    umnia_business, umnia_stock_writer, umnia_custody_snapshot, umnia_master_editor, umnia_workspace_archive;

CREATE TABLE IF NOT EXISTS umnia_management.controls (
    target uuid NOT NULL,
    module text NOT NULL, -- empty for a global business identity
    blocked boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL DEFAULT 0,
    PRIMARY KEY(target,module)
);
CREATE TABLE IF NOT EXISTS umnia_management.audit (
    request_id uuid PRIMARY KEY,
    actor uuid NOT NULL,
    broker name NOT NULL DEFAULT session_user,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    action text NOT NULL,
    target uuid,
    module text NOT NULL,
    reason text NOT NULL,
    fingerprint bytea NOT NULL,
    outcome boolean NOT NULL
);
REVOKE ALL ON ALL TABLES IN SCHEMA umnia_management FROM PUBLIC, umnia_management;
GRANT SELECT, INSERT ON umnia_management.audit TO umnia_management_exec;
GRANT SELECT, INSERT, UPDATE ON umnia_management.controls TO umnia_management_exec;
GRANT USAGE ON SCHEMA app, public TO umnia_management_exec;
-- Existing permissive RLS expressions reference these even for unrelated roles.
GRANT EXECUTE ON FUNCTION app.is_member(uuid,uuid), app.has_permission(uuid,uuid,text) TO umnia_management_exec;
GRANT SELECT(subject_id,workspace_id) ON public.workspace_memberships TO umnia_management_exec;
GRANT SELECT(id,email) ON public.identity_subjects TO umnia_management_exec;
GRANT SELECT(id,name), UPDATE(id) ON public.workspaces TO umnia_management_exec;
GRANT SELECT(subject_id,expires_at), DELETE ON public.sessions TO umnia_management_exec;
GRANT SELECT ON public.module_installations, public.module_entitlements, public.module_registry TO umnia_management_exec;
CREATE INDEX IF NOT EXISTS management_subject_sessions ON public.sessions(subject_id,expires_at);

DO $policies$
DECLARE rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['identity_subjects','workspaces','sessions','module_installations','module_entitlements'] LOOP
        EXECUTE format('DROP POLICY IF EXISTS management_read ON public.%I',rel);
        EXECUTE format('CREATE POLICY management_read ON public.%I FOR SELECT TO umnia_management_exec USING (true)',rel);
    END LOOP;
END
$policies$;
DROP POLICY IF EXISTS management_lock ON public.workspaces;
CREATE POLICY management_lock ON public.workspaces FOR UPDATE TO umnia_management_exec USING(true) WITH CHECK(false);
DROP POLICY IF EXISTS management_delete ON public.sessions;
CREATE POLICY management_delete ON public.sessions FOR DELETE TO umnia_management_exec USING(true);

-- Login and suspension take the same row lock until commit. An insert that
-- wins the lock is revoked by the following suspension, otherwise it fails.
CREATE OR REPLACE FUNCTION umnia_management.check_login() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $login$
DECLARE denied boolean;
BEGIN
    INSERT INTO umnia_management.controls(target,module) VALUES (NEW.subject_id,'') ON CONFLICT DO NOTHING;
    SELECT blocked INTO STRICT denied FROM umnia_management.controls
        WHERE target=NEW.subject_id AND module='' FOR UPDATE;
    IF denied THEN
        RAISE EXCEPTION 'account unavailable' USING ERRCODE='U0001';
    END IF;
    RETURN NEW;
END
$login$;
ALTER FUNCTION umnia_management.check_login() OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.check_login() FROM PUBLIC;
CREATE OR REPLACE TRIGGER management_login BEFORE INSERT OR UPDATE ON public.sessions
    FOR EACH ROW EXECUTE FUNCTION umnia_management.check_login();

CREATE OR REPLACE FUNCTION umnia_management.module_allowed(ws uuid, app_id text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $allowed$
    SELECT ws=NULLIF(current_setting('app.current_workspace_id',true),'')::uuid
        AND app_id<>'' AND NOT EXISTS (SELECT FROM umnia_management.controls
            WHERE target=ws AND module=app_id AND blocked)
$allowed$;
ALTER FUNCTION umnia_management.module_allowed(uuid,text) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.module_allowed(uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION umnia_management.module_allowed(uuid,text)
    TO umnia_business, umnia_stock_writer, umnia_custody_snapshot, umnia_master_editor, umnia_workspace_archive;
DROP POLICY IF EXISTS management_access ON public.module_entitlements;
CREATE POLICY management_access ON public.module_entitlements AS RESTRICTIVE TO umnia_business,umnia_stock_writer
    USING (umnia_management.module_allowed(workspace_id,module_id));
DROP POLICY IF EXISTS management_access ON public.module_installations;
CREATE POLICY management_access ON public.module_installations AS RESTRICTIVE TO umnia_business,umnia_stock_writer
    USING (umnia_management.module_allowed(workspace_id,module_id));

-- Preserve historical SELECT for stock exclusivity and customer deposit
-- totals. Serialize writes with pauses, including privileged writer routines.
CREATE OR REPLACE FUNCTION umnia_management.check_write() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $write$
DECLARE ws uuid := CASE WHEN TG_OP='DELETE' THEN OLD.workspace_id ELSE NEW.workspace_id END;
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed'
        OR (TG_OP='UPDATE' AND OLD.workspace_id<>NEW.workspace_id) THEN
        RAISE EXCEPTION 'unsafe module write' USING ERRCODE='42501';
    END IF;
    PERFORM FROM public.workspaces WHERE id=ws FOR UPDATE;
    IF NOT FOUND OR EXISTS (SELECT FROM umnia_management.controls
            WHERE target=ws AND module=TG_ARGV[0] AND blocked) THEN
        RAISE EXCEPTION 'application paused' USING ERRCODE='42501';
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END
$write$;
ALTER FUNCTION umnia_management.check_write() OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.check_write() FROM PUBLIC;
DO $guards$
DECLARE grp record;
BEGIN
    FOR grp IN SELECT module, unnest(string_to_array(tables,' ')) rel FROM (VALUES
        ('rental.basic','physical_assets price_versions rental_contracts rental_agreed_prices rental_holds rental_late_fee_settings asset_component_rosters rental_custody rental_custody_sets rental_fixed_fee_snapshots rental_component_receipts rental_component_receipt_items rental_damage_assessments rental_exchanges'),
        ('finance.basic','rental_payment_proposals rental_payments rental_payment_reversal_proposals rental_payment_reversals customer_deposit_adjustments'),
        ('inventory.basic','inventory_items inventory_movements')
    ) groups(module,tables) LOOP
        EXECUTE format('CREATE OR REPLACE TRIGGER management_write BEFORE INSERT OR UPDATE OR DELETE ON public.%I
            FOR EACH ROW WHEN (current_user IN (''umnia_business'',''umnia_stock_writer'',''umnia_custody_snapshot'',''umnia_master_editor'',''umnia_workspace_archive''))
            EXECUTE FUNCTION umnia_management.check_write(%L)',grp.rel,grp.module);
    END LOOP;
END
$guards$;

CREATE OR REPLACE VIEW umnia_management.directory WITH (security_invoker=true) AS
    SELECT u.id, u.email AS label, coalesce(c.blocked,false) AS blocked,
        md5(jsonb_build_array(u.id,u.email,coalesce(c.revision,0))::text) AS version
    FROM public.identity_subjects u
    LEFT JOIN umnia_management.controls c ON c.target=u.id AND c.module='';

CREATE OR REPLACE VIEW umnia_management.applications WITH (security_invoker=true) AS
    SELECT w.id, w.name AS label, e.module_id AS module, coalesce(c.blocked,false) AS blocked,
        coalesce(i.status='active' AND e.version=i.version,false) AS active,
        md5(jsonb_build_array(w.id,w.name,e.module_id,e.version,extract(epoch FROM e.granted_at),
            i.version,i.status,extract(epoch FROM i.updated_at),coalesce(c.revision,0))::text) AS version
    FROM public.module_entitlements e JOIN public.workspaces w ON w.id=e.workspace_id
    LEFT JOIN public.module_installations i USING (workspace_id,module_id)
    LEFT JOIN umnia_management.controls c ON c.target=w.id AND c.module=e.module_id;
GRANT SELECT ON umnia_management.directory, umnia_management.applications TO umnia_management_exec;

CREATE OR REPLACE FUNCTION umnia_management.dispatch(request jsonb) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $dispatch$
DECLARE
    op text := coalesce(request->>'action','');
    actor_id uuid := (request->>'actor')::uuid;
    rid uuid := (request->>'request_id')::uuid;
    dest uuid := nullif(request->>'target','')::uuid;
    app_id text := coalesce(request->>'module','');
    explanation text := btrim(coalesce(request->>'reason',''));
    expected text := coalesce(request->>'version','');
    term text := lower(btrim(coalesce(request->>'search','')));
    page_num int := coalesce((request->>'page')::int,1);
    listing boolean := op IN ('list_users','list_apps');
    application boolean := op IN ('pause_module','resume_module');
    prior umnia_management.audit%ROWTYPE;
    digest bytea := sha256(convert_to(request::text,'UTF8'));
    entries jsonb;
    accepted boolean := false;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member=r.oid
        WHERE r.rolname=session_user AND r.rolname ~ '^umnia_broker_[a-z0-9_]+$'
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
          AND m.roleid='umnia_management'::regrole AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE (x.member=r.oid AND x.roleid<>m.roleid) OR x.roleid=r.oid))
    THEN RAISE EXCEPTION 'dedicated broker required' USING ERRCODE='42501'; END IF;

    IF actor_id IS NULL OR rid IS NULL OR actor_id='00000000-0000-0000-0000-000000000000'
        OR rid='00000000-0000-0000-0000-000000000000'
        OR current_setting('transaction_isolation')<>'read committed'
        OR request - ARRAY['action','actor','request_id','target','module','reason','search','page','version'] <> '{}'::jsonb
        OR (listing AND (page_num NOT BETWEEN 1 AND 1000000 OR length(term)>128 OR dest IS NOT NULL OR app_id<>''))
        OR (NOT listing AND (dest IS NULL OR length(explanation) NOT BETWEEN 3 AND 256
            OR expected !~ '^[0-9a-f]{32}$' OR application<>(app_id<>'') OR length(app_id)>128
            OR (NOT application AND op NOT IN ('suspend_user','resume_user','revoke_sessions'))))
    THEN RAISE EXCEPTION 'invalid management request' USING ERRCODE='22023'; END IF;

    PERFORM pg_advisory_xact_lock(hashtextextended(rid::text,0));
    SELECT * INTO prior FROM umnia_management.audit WHERE request_id=rid;
    IF FOUND THEN
        IF prior.fingerprint<>digest OR prior.broker<>session_user THEN
            RAISE EXCEPTION 'request id conflict' USING ERRCODE='22023';
        END IF;
        IF NOT listing THEN RETURN jsonb_build_object('ok',prior.outcome); END IF;
    END IF;

    IF listing THEN
        IF op='list_users' THEN
            SELECT jsonb_agg(to_jsonb(d) || jsonb_build_object('sessions',
                (SELECT count(*) FROM public.sessions WHERE subject_id=d.id AND expires_at>now())) ORDER BY d.id)
            INTO entries FROM (SELECT * FROM umnia_management.directory
                WHERE strpos(lower(label),term)>0 OR strpos(id::text,term)>0
                ORDER BY id LIMIT 11 OFFSET (page_num-1)*10) d;
        ELSE
            SELECT jsonb_agg(to_jsonb(a) ORDER BY a.id,a.module) INTO entries FROM
                (SELECT * FROM umnia_management.applications WHERE strpos(lower(label),term)>0
                    OR strpos(id::text,term)>0 OR strpos(module,term)>0
                    ORDER BY id,module LIMIT 11 OFFSET (page_num-1)*10) a;
        END IF;
        accepted := true;
    ELSIF application THEN
        PERFORM FROM public.workspaces WHERE id=dest FOR UPDATE;
        SELECT EXISTS (SELECT FROM umnia_management.applications a
            WHERE a.id=dest AND a.module=app_id AND a.version=expected AND a.blocked=(op='resume_module'))
            INTO accepted;
        -- Do not strand a mandatory consumer of a paused capability.
        IF accepted AND op='pause_module' THEN
            SELECT NOT EXISTS (
                SELECT FROM public.module_installations i JOIN public.module_registry r USING(module_id,version)
                CROSS JOIN LATERAL jsonb_array_elements(r.manifest->'requires') req
                JOIN public.module_entitlements e ON e.workspace_id=i.workspace_id AND e.module_id=app_id
                JOIN public.module_registry provider ON (provider.module_id,provider.version)=(e.module_id,e.version)
                WHERE i.workspace_id=dest AND i.module_id<>app_id AND i.status='active'
                    AND req->>'optional' IS DISTINCT FROM 'true'
                    AND provider.manifest->'provides' ? (req->>'capability')
            ) INTO accepted;
        ELSIF accepted AND op='resume_module' THEN
            -- A competing edition may have been activated while this one
            -- was invisible. Do not bypass the business activation guard.
            SELECT NOT EXISTS (
                SELECT FROM public.module_installations i JOIN public.module_registry r USING(module_id,version)
                JOIN public.module_installations other ON other.workspace_id=i.workspace_id
                    AND other.status='active' AND other.module_id<>i.module_id
                JOIN public.module_registry alt ON (alt.module_id,alt.version)=(other.module_id,other.version)
                WHERE i.workspace_id=dest AND i.module_id=app_id AND i.status='active'
                    AND (r.manifest->'conflicts' ? other.module_id OR alt.manifest->'conflicts' ? i.module_id
                        OR r.manifest->>'exclusive_group'=alt.manifest->>'exclusive_group')
            ) INTO accepted;
        END IF;
    ELSIF EXISTS (SELECT FROM public.identity_subjects WHERE id=dest) THEN
        INSERT INTO umnia_management.controls(target,module) VALUES(dest,'') ON CONFLICT DO NOTHING;
        PERFORM FROM umnia_management.controls WHERE target=dest AND module='' FOR UPDATE;
        SELECT EXISTS (SELECT FROM umnia_management.directory d WHERE d.id=dest AND d.version=expected
            AND (op='revoke_sessions' OR d.blocked=(op='resume_user'))) INTO accepted;
        IF accepted AND op IN ('suspend_user','revoke_sessions') THEN
            DELETE FROM public.sessions WHERE subject_id=dest;
        END IF;
    END IF;

    IF accepted AND NOT listing THEN
        INSERT INTO umnia_management.controls AS c(target,module,blocked,revision)
            VALUES(dest,app_id,op IN ('suspend_user','pause_module'),1)
        ON CONFLICT(target,module) DO UPDATE SET revision=c.revision+1,
            blocked=CASE WHEN op='revoke_sessions' THEN c.blocked ELSE excluded.blocked END;
    END IF;
    IF prior.request_id IS NULL THEN
        INSERT INTO umnia_management.audit(request_id,actor,action,target,module,reason,fingerprint,outcome)
            VALUES(rid,actor_id,op,dest,app_id,CASE WHEN listing THEN '' ELSE explanation END,digest,accepted);
    END IF;
    IF listing THEN
        entries := coalesce(entries,'[]'::jsonb);
        RETURN jsonb_build_object('items',entries-10,'more',jsonb_array_length(entries)>10);
    END IF;
    RETURN jsonb_build_object('ok',accepted);
END
$dispatch$;
ALTER FUNCTION umnia_management.dispatch(jsonb) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.dispatch(jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION umnia_management.dispatch(jsonb) TO umnia_management;
