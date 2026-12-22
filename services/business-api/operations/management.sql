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
GRANT SELECT(workspace_id,action,created_at) ON public.audit_events TO umnia_management_exec;
CREATE INDEX IF NOT EXISTS management_usage_time ON public.audit_events(created_at) INCLUDE (workspace_id,action);
CREATE INDEX IF NOT EXISTS management_subject_sessions ON public.sessions(subject_id,expires_at);

DO $policies$
DECLARE rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['identity_subjects','workspaces','sessions','audit_events','module_installations','module_entitlements'] LOOP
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

-- Commercial records never contain provider credentials. Profiles reference host secrets.
CREATE TABLE IF NOT EXISTS umnia_management.offers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind text NOT NULL CHECK(kind IN ('level','plan','discount','voucher','bank','qris')),
    code text NOT NULL CHECK(code ~ '^[A-Z0-9_-]{2,32}$'),
    label text NOT NULL CHECK(length(label) BETWEEN 2 AND 100),
    module text NOT NULL DEFAULT '',
    tier text NOT NULL DEFAULT '',
    price bigint NOT NULL DEFAULT 0 CHECK(price BETWEEN 0 AND 999999999999),
    duration integer NOT NULL DEFAULT 0 CHECK(duration BETWEEN 0 AND 3650),
    unit text NOT NULL DEFAULT '' CHECK(unit IN ('','day','week','month','year')),
    percent integer NOT NULL DEFAULT 0 CHECK(percent BETWEEN 0 AND 100),
    starts date, ends date, quota integer NOT NULL DEFAULT 0 CHECK(quota>=0),
    destination text NOT NULL DEFAULT '' CHECK(length(destination)<=160),
    key_ref text NOT NULL DEFAULT '' CHECK(key_ref='' OR key_ref ~ '^UMNIA_PAY_[A-Z0-9_]{2,64}$'),
    webhook text NOT NULL DEFAULT '', callback text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true, updated timestamptz NOT NULL DEFAULT now(),
    UNIQUE(kind,code)
);
ALTER TABLE umnia_management.offers ADD COLUMN IF NOT EXISTS trial_days integer NOT NULL DEFAULT 0
    CHECK(trial_days BETWEEN 0 AND 3650 AND (trial_days=0 OR kind='plan'));
ALTER TABLE umnia_management.offers ADD COLUMN IF NOT EXISTS items text NOT NULL DEFAULT ''
    CHECK(items='' OR (kind='plan' AND module='bundle.basic' AND trial_days=0));
-- A trial is access history, not a sale. Keep it after expiry or a change of owner.
CREATE TABLE IF NOT EXISTS umnia_management.trials (
    workspace uuid NOT NULL REFERENCES public.workspaces(id),
    module text NOT NULL, subject uuid NOT NULL REFERENCES public.identity_subjects(id),
    offer uuid NOT NULL REFERENCES umnia_management.offers(id),
    valid_from timestamptz NOT NULL, valid_until timestamptz NOT NULL CHECK(valid_until>valid_from),
    PRIMARY KEY(workspace,module)
);
REVOKE ALL ON umnia_management.trials FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT,INSERT ON umnia_management.trials TO umnia_management_exec;
CREATE TABLE IF NOT EXISTS umnia_management.members (
    subject uuid PRIMARY KEY REFERENCES public.identity_subjects(id),
    tier text NOT NULL, valid_until date NOT NULL, updated timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS umnia_management.vip_changes (
    request_id uuid PRIMARY KEY, subject uuid NOT NULL, previous jsonb, assigned jsonb,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS vip_changes_subject ON umnia_management.vip_changes(subject,changed_at DESC);
REVOKE ALL ON umnia_management.vip_changes FROM PUBLIC,umnia_management;
GRANT SELECT, INSERT ON umnia_management.vip_changes TO umnia_management_exec;
CREATE TABLE IF NOT EXISTS umnia_management.receipts (
    id uuid PRIMARY KEY, subject uuid NOT NULL REFERENCES public.identity_subjects(id),
    workspace uuid NOT NULL REFERENCES public.workspaces(id), module text NOT NULL,
    reference text UNIQUE NOT NULL CHECK(reference ~ '^[A-Z0-9._/-]{3,80}$'),
    amount bigint NOT NULL CHECK(amount>=0), paid_at timestamptz NOT NULL DEFAULT now(),
    valid_from timestamptz NOT NULL, valid_until timestamptz NOT NULL,
    plan jsonb NOT NULL, promo jsonb, channel jsonb NOT NULL
);
CREATE INDEX IF NOT EXISTS receipt_date ON umnia_management.receipts(paid_at DESC,id);
CREATE INDEX IF NOT EXISTS receipt_expiry ON umnia_management.receipts(workspace,module,valid_until DESC);
CREATE INDEX IF NOT EXISTS receipt_promo ON umnia_management.receipts((promo->>'id'));
REVOKE ALL ON umnia_management.offers,umnia_management.members,umnia_management.receipts FROM PUBLIC,umnia_management;
GRANT SELECT,INSERT,UPDATE ON umnia_management.offers,umnia_management.members TO umnia_management_exec;
GRANT SELECT,INSERT ON umnia_management.receipts TO umnia_management_exec;
GRANT SELECT(owner_subject_id) ON public.workspaces TO umnia_management_exec;
GRANT INSERT(module_id,version,manifest) ON public.module_registry TO umnia_management_exec;
GRANT INSERT ON public.module_entitlements TO umnia_management_exec;
DROP POLICY IF EXISTS commerce_grant ON public.module_entitlements;
CREATE POLICY commerce_grant ON public.module_entitlements FOR INSERT TO umnia_management_exec
    WITH CHECK (source='subscription' AND module_id IN ('rental.basic','inventory.basic','finance.basic','finance.advanced') AND version='0.1.0');
CREATE TABLE IF NOT EXISTS umnia_management.subscription_orders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    subject uuid NOT NULL REFERENCES public.identity_subjects(id),
    workspace uuid NOT NULL REFERENCES public.workspaces(id),
    module text NOT NULL,
    reference text NOT NULL CHECK(reference ~ '^[A-Z0-9._/-]{3,80}$'),
    payment jsonb NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    decision_id uuid UNIQUE,
    UNIQUE(workspace,reference)
);
ALTER TABLE umnia_management.subscription_orders DROP CONSTRAINT IF EXISTS subscription_orders_status_check;
ALTER TABLE umnia_management.subscription_orders ADD CONSTRAINT subscription_orders_status_check
    CHECK(status IN ('pending','approved','rejected','cancelled'));
CREATE UNIQUE INDEX IF NOT EXISTS subscription_pending_module
    ON umnia_management.subscription_orders(workspace,module) WHERE status='pending';
CREATE INDEX IF NOT EXISTS subscription_pending_subject
    ON umnia_management.subscription_orders(subject,created_at,id) WHERE status='pending';
CREATE INDEX IF NOT EXISTS subscription_history
    ON umnia_management.subscription_orders(workspace,created_at DESC,id);
REVOKE ALL ON umnia_management.subscription_orders FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT,INSERT,UPDATE(status,decision_id) ON umnia_management.subscription_orders TO umnia_management_exec;
-- Keep original receipts immutable. A replacement consumes all remaining
-- periods of the old edition, including prepaid renewals, exactly once.
CREATE TABLE IF NOT EXISTS umnia_management.edition_credits (
    original uuid PRIMARY KEY REFERENCES umnia_management.receipts(id),
    replacement uuid NOT NULL REFERENCES umnia_management.receipts(id),
    CHECK (original<>replacement)
);
REVOKE ALL ON umnia_management.edition_credits FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT,INSERT ON umnia_management.edition_credits TO umnia_management_exec;
-- One transfer and one unique receipt. Expand only the purchased lines for
-- access, per-module sales and Finance credit. Keep the checkout snapshot immutable.
CREATE OR REPLACE VIEW umnia_management.paid_periods WITH (security_invoker=true) AS
    SELECT r.* FROM umnia_management.receipts r WHERE module<>'bundle.basic'
    UNION ALL
    SELECT r.id,r.subject,r.workspace,line.module,r.reference,line.amount,r.paid_at,
           r.valid_from,r.valid_until,r.plan,r.promo,r.channel
    FROM umnia_management.receipts r
    CROSS JOIN LATERAL jsonb_to_recordset(r.plan->'lines') line(module text,amount bigint,owned boolean)
    WHERE r.module='bundle.basic' AND NOT line.owned;
REVOKE ALL ON umnia_management.paid_periods FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT ON umnia_management.paid_periods TO umnia_management_exec;
CREATE OR REPLACE VIEW umnia_management.open_periods WITH (security_invoker=true) AS
    SELECT r.* FROM umnia_management.paid_periods r
    WHERE r.module NOT IN ('finance.basic','finance.advanced') OR NOT EXISTS(SELECT FROM umnia_management.edition_credits x WHERE x.original=r.id);
REVOKE ALL ON umnia_management.open_periods FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT ON umnia_management.open_periods TO umnia_management_exec;

GRANT INSERT(workspace_id,module_id,version,status,activated_by,activated_at,updated_at),
    UPDATE(status,activated_at,activated_by,deactivated_at,updated_at) ON public.module_installations TO umnia_management_exec;
DROP POLICY IF EXISTS edition_insert ON public.module_installations;
CREATE POLICY edition_insert ON public.module_installations FOR INSERT TO umnia_management_exec
    WITH CHECK (module_id IN ('finance.basic','finance.advanced') AND version='0.1.0');
DROP POLICY IF EXISTS edition_update ON public.module_installations;
CREATE POLICY edition_update ON public.module_installations FOR UPDATE TO umnia_management_exec
    USING (module_id IN ('finance.basic','finance.advanced') AND version='0.1.0')
    WITH CHECK (module_id IN ('finance.basic','finance.advanced') AND version='0.1.0');

CREATE OR REPLACE FUNCTION umnia_management.current_access(ws uuid, app_id text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $access$
    SELECT NOT EXISTS(SELECT FROM public.module_entitlements WHERE workspace_id=ws AND module_id=app_id AND source='subscription')
        OR EXISTS(SELECT FROM umnia_management.trials WHERE workspace=ws AND module=app_id
                  AND valid_from<=statement_timestamp() AND valid_until>statement_timestamp())
        OR EXISTS(SELECT FROM umnia_management.open_periods WHERE workspace=ws AND module=app_id
                  AND valid_from<=statement_timestamp() AND valid_until>statement_timestamp())
$access$;
ALTER FUNCTION umnia_management.current_access(uuid,text) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.current_access(uuid,text) FROM PUBLIC;
-- Credits are a Finance-only ledger derived from immutable receipt snapshots.
CREATE OR REPLACE FUNCTION umnia_management.finance_credit(ws uuid) RETURNS bigint
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,pg_temp AS $credit$
    SELECT coalesce(sum((plan->>'credit')::bigint-(plan->>'applied')::bigint),0)::bigint
    FROM umnia_management.paid_periods WHERE workspace=ws AND module IN ('finance.basic','finance.advanced')
$credit$;
REVOKE ALL ON FUNCTION umnia_management.finance_credit(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION umnia_management.finance_credit(uuid) TO umnia_management_exec;
CREATE OR REPLACE FUNCTION umnia_management.commerce(op text, payload jsonb, subject_id uuid, rid uuid, explanation text)
RETURNS jsonb LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp SET timezone='Asia/Jakarta' AS $shop$
DECLARE
    purchase umnia_management.subscription_orders%ROWTYPE;
    o umnia_management.offers%ROWTYPE;
    p umnia_management.offers%ROWTYPE;
    ch umnia_management.offers%ROWTYPE;
    ws uuid := (payload->>'workspace')::uuid;
    tier_code text;
    previous text;
    credit bigint:=0;
    priced_at timestamptz:=now();
    first_expiry timestamptz;
    carried bigint:=0;
    applied bigint:=0;
    breakdown jsonb:='{}';
    lines jsonb:='[]';
    part record;
    owned boolean;
    line_due bigint;
    old_ids uuid[];
    period_end timestamptz;
    approved boolean:=false;
    due bigint;
    start_at timestamptz;
    end_at timestamptz;
    results jsonb;
    origin text;
    app_code text;
    old_vip jsonb;
    revision text;
    item_id uuid := (payload->>'id')::uuid;
    cutoff timestamptz;
    offset_rows int := (coalesce((payload->>'page')::int,1)-1)*10;
BEGIN
    IF op='store' AND payload->>'kind' IN ('income','subscriptions') THEN
        cutoff := (payload->>'as_of')::timestamptz;
        IF cutoff IS NULL OR cutoff>now() OR cutoff<now()-interval '24 hours'
            OR subject_id IS NOT NULL OR offset_rows NOT BETWEEN 0 AND 9999990
            OR payload - ARRAY['kind','page','days','as_of'] <> '{}' OR coalesce(payload->>'days','') NOT IN ('1','7','30','90')
        THEN RAISE EXCEPTION 'invalid receipt query'; END IF;
        IF payload->>'kind'='subscriptions' THEN
            -- Renewals start at the previous expiry. Group the full paid chain before filtering.
            WITH active AS (
                SELECT r.subject,r.workspace,r.module,max(r.valid_until) AS expires
                FROM umnia_management.paid_periods r
                WHERE r.paid_at<=cutoff AND r.valid_until>cutoff
                    AND (r.module NOT IN ('finance.basic','finance.advanced') OR NOT EXISTS(SELECT FROM umnia_management.edition_credits x
                        JOIN umnia_management.receipts n ON n.id=x.replacement
                        WHERE x.original=r.id AND n.paid_at<=cutoff))
                GROUP BY r.subject,r.workspace,r.module
                HAVING min(r.valid_from)<=cutoff
            ), due_soon AS (
                SELECT * FROM active WHERE expires<=cutoff+interval '7 days'
            ), customers AS (
                SELECT a.subject,a.workspace,a.module,a.expires,w.name AS label,u.email AS customer
                FROM active a JOIN public.workspaces w ON w.id=a.workspace
                JOIN public.identity_subjects u ON u.id=a.subject
                ORDER BY a.expires,a.workspace,a.module,a.subject LIMIT 11 OFFSET offset_rows
            ), sales AS (
                SELECT module,count(*) AS purchases,sum(amount) AS total
                FROM umnia_management.paid_periods
                WHERE paid_at BETWEEN (cutoff::date-((payload->>'days')::int-1))::timestamptz AND cutoff AND amount>0
                GROUP BY module ORDER BY purchases DESC,total DESC,module LIMIT 10
            )
            SELECT jsonb_build_object(
                'subscriptions',jsonb_build_object('active',(SELECT count(DISTINCT subject) FROM active),
                    'expiring',(SELECT count(DISTINCT subject) FROM due_soon),
                    'sales',coalesce((SELECT jsonb_agg(jsonb_build_object('module',module,'purchases',purchases,'income',total::text)
                        ORDER BY purchases DESC,total DESC,module) FROM sales),'[]')),
                'records',coalesce(jsonb_agg(jsonb_build_object('module',module,'valid_until',expires,'label',label,'customer',customer)
                    ORDER BY expires,workspace,module,subject),'[]')-10,'more',count(*)>10)
            INTO results FROM customers;
            RETURN results;
        END IF;
        SELECT jsonb_agg((to_jsonb(x)-CASE WHEN x.lines IS NULL THEN 'lines' ELSE '' END) ORDER BY x.paid_at DESC,x.id) INTO results FROM (
            SELECT r.id,r.reference,r.amount,r.module,r.paid_at,r.valid_until,w.name AS label,
                r.plan->>'code' AS code,r.plan->>'lines' AS lines,r.channel->>'label' AS destination,r.promo->>'code' AS promo
            FROM umnia_management.receipts r JOIN public.workspaces w ON w.id=r.workspace
            WHERE r.paid_at BETWEEN (cutoff::date-((payload->>'days')::int-1))::timestamptz AND cutoff
            ORDER BY r.paid_at DESC,r.id LIMIT 11 OFFSET offset_rows
        ) x;
        RETURN jsonb_build_object('records',coalesce(results,'[]')-10,'more',coalesce(jsonb_array_length(results)>10,false));
    END IF;
    IF jsonb_typeof(payload) IS DISTINCT FROM 'object' OR offset_rows NOT BETWEEN 0 AND 9999990
        OR payload - ARRAY['kind','code','label','module','tier','price','duration','unit','trial_days','items','percent','starts','ends','quota',
            'destination','key_ref','webhook','callback','workspace','id','promo','channel','reference','amount','page','updated','revision','description','edition','release','decision'] <> '{}'
    THEN RAISE EXCEPTION 'invalid fields'; END IF;
    IF op='store' THEN
        IF payload->>'kind'='orders' THEN
            SELECT jsonb_agg((to_jsonb(x)-CASE WHEN x.lines IS NULL THEN 'lines' ELSE '' END) ORDER BY x.updated,x.id) INTO results FROM (
                SELECT r.id,r.workspace,w.name AS label,r.module,plan.code,r.reference,(r.payment->>'amount')::bigint AS amount,
                    channel.label AS destination,r.payment->>'lines' AS lines,r.payment->>'previous' AS previous,r.payment->>'credit' AS credit,
                    r.payment->>'applied' AS applied,r.payment->>'remaining' AS remaining,r.payment->>'quote_until' AS quote_until,
                    r.created_at AS updated,r.payment->>'revision' AS revision
                FROM umnia_management.subscription_orders r
                JOIN public.workspaces w ON w.id=r.workspace
                JOIN umnia_management.offers plan ON plan.id=(r.payment->>'id')::uuid
                JOIN umnia_management.offers channel ON channel.id=(r.payment->>'channel')::uuid
                WHERE r.subject=subject_id AND r.status='pending'
                ORDER BY r.created_at,r.id LIMIT 11 OFFSET offset_rows
            ) x;
        ELSIF payload->>'kind'='catalog' THEN
            SELECT jsonb_agg(to_jsonb(x)) INTO results FROM (
                SELECT module_id AS module,version AS release,registered_at AS updated,manifest#>>'{display,name_id}' AS label,
                    module_id IN ('finance.basic','inventory.basic','rental.basic','finance.advanced') AND version='0.1.0' AS enabled
                FROM public.module_registry ORDER BY registered_at DESC,module_id LIMIT 11 OFFSET offset_rows
            ) x;
        ELSIF payload->>'kind'='receipts' THEN
            SELECT jsonb_agg(to_jsonb(x)-CASE WHEN x.lines IS NULL THEN 'lines' ELSE '' END) INTO results FROM (
                SELECT r.reference,r.amount,r.module,r.paid_at,r.valid_until,w.name AS label,r.plan->>'code' AS code,r.plan->>'lines' AS lines,
                    r.channel->>'label' AS destination,r.promo->>'code' AS promo
                FROM umnia_management.receipts r JOIN public.workspaces w ON w.id=r.workspace
                WHERE r.subject=subject_id ORDER BY r.paid_at DESC,r.id LIMIT 11 OFFSET offset_rows
            ) x;
        ELSIF payload->>'kind'='businesses' THEN
            SELECT jsonb_agg(to_jsonb(x)) INTO results FROM (
                SELECT id,name AS label FROM public.workspaces WHERE owner_subject_id=subject_id ORDER BY name,id LIMIT 11 OFFSET offset_rows
            ) x;
        ELSE
            SELECT jsonb_agg(to_jsonb(x)-CASE WHEN x.trial_days=0 THEN 'trial_days' ELSE '' END
                -CASE WHEN x.items='' THEN 'items' ELSE '' END) INTO results FROM (
                SELECT a.*, (SELECT count(*) FROM umnia_management.receipts WHERE promo->>'id'=a.id::text) AS used
                FROM umnia_management.offers a WHERE a.kind=payload->>'kind'
                ORDER BY code LIMIT 11 OFFSET offset_rows
            ) x;
        END IF;
        RETURN jsonb_build_object('records',coalesce(results,'[]')-10,'more',coalesce(jsonb_array_length(results)>10,false));
    END IF;
    -- Serialize the low-volume administrative writes, including quota checks.
    PERFORM pg_advisory_xact_lock(810041228);
    IF op='review_order' THEN
        SELECT * INTO purchase FROM umnia_management.subscription_orders
            WHERE id=item_id AND subject=subject_id AND status='pending'
              AND payment->>'revision'=payload->>'revision' FOR UPDATE;
        IF NOT FOUND OR payload - ARRAY['id','revision','decision'] <> '{}'
            OR coalesce(payload->>'decision','') NOT IN ('approve','reject')
        THEN RETURN '{"ok":false}'; END IF;
        UPDATE umnia_management.subscription_orders
            SET status=CASE WHEN payload->>'decision'='approve' THEN 'approved' ELSE 'rejected' END,decision_id=rid
            WHERE id=item_id;
        -- A stale quote or duplicate receipt rolls back the status change too.
        IF payload->>'decision'='approve' THEN
            IF umnia_management.commerce('pay',purchase.payment-'lines'-'credit'-'previous'-'applied'-'remaining'-'quote_until',subject_id,rid,explanation) IS DISTINCT FROM '{"ok":true}'::jsonb
            THEN RAISE EXCEPTION 'payment no longer valid'; END IF;
        END IF;
    ELSIF op='register_module' THEN
        app_code:=payload->>'module';
        IF app_code IS NULL OR app_code !~ '^[a-z][a-z0-9]{1,39}[.](basic|standard|advanced)$'
            OR coalesce(payload->>'release','') !~ '^[0-9]{1,6}[.][0-9]{1,6}[.][0-9]{1,6}$'
            OR length(btrim(coalesce(payload->>'label',''))) NOT BETWEEN 2 AND 100
            OR length(btrim(coalesce(payload->>'description',''))) NOT BETWEEN 3 AND 250
            OR EXISTS(SELECT FROM public.module_registry WHERE module_id=app_code)
        THEN RETURN '{"ok":false}'; END IF;
        -- A catalogue declaration advertises no executable service or access.
        INSERT INTO public.module_registry(module_id,version,manifest) VALUES(app_code,payload->>'release',
          jsonb_build_object('schema_version','0.4','id',app_code,'version',payload->>'release',
            'family',split_part(app_code,'.',1),'edition',split_part(app_code,'.',2),
            'display',jsonb_build_object('name_id',payload->>'label','description_id',payload->>'description'),
            'provides',jsonb_build_array(app_code||'.preview'),'requires','[]'::jsonb,'conflicts','[]'::jsonb,
            'exclusive_group',split_part(app_code,'.',1)||'-edition',
            'data_ownership','{"schemas":[],"downgrade_strategy":"requires_manual_review"}'::jsonb,
            'simulation_dataset',jsonb_build_object('required',true,'schema_id',app_code||'.sample',
                'validation_profile','manual_review','refresh_policy','manual_with_review'),
            'security','{"risk_class":"high","needs_approval_for_mutations":true}'::jsonb,
            'backup','{"scope":"workspace","tables":[]}'::jsonb));
    ELSIF op='create_offer' THEN
        INSERT INTO umnia_management.offers(kind,code,label,module,tier,price,duration,unit,trial_days,items,percent,starts,ends,quota,destination,key_ref,webhook,callback)
        VALUES(payload->>'kind',payload->>'code',btrim(payload->>'label'),coalesce(payload->>'module',''),
          coalesce(payload->>'tier',''),coalesce((payload->>'price')::bigint,0),coalesce((payload->>'duration')::int,0),
          coalesce(payload->>'unit',''),coalesce((payload->>'trial_days')::int,0),coalesce(payload->>'items',''),coalesce((payload->>'percent')::int,0),(payload->>'starts')::date,
          (payload->>'ends')::date,coalesce((payload->>'quota')::int,0),coalesce(payload->>'destination',''),
          coalesce(payload->>'key_ref',''),coalesce(payload->>'webhook',''),coalesce(payload->>'callback',''))
        RETURNING * INTO o;
        IF o.module='bundle.basic' THEN
            IF o.kind<>'plan' OR jsonb_typeof(o.items::jsonb)<>'object'
                OR (SELECT count(*) FROM jsonb_each(o.items::jsonb)) NOT BETWEEN 2 AND 3
                OR o.items::jsonb ?& ARRAY['finance.basic','finance.advanced']
                OR EXISTS(SELECT FROM jsonb_each_text(o.items::jsonb)
                    WHERE key NOT IN ('inventory.basic','rental.basic','finance.basic','finance.advanced')
                      OR value IS NULL OR value !~ '^[1-9][0-9]{0,11}$')
                OR (SELECT sum(value::bigint) FROM jsonb_each_text(o.items::jsonb))<>o.price
            THEN RAISE EXCEPTION 'invalid bundle'; END IF;
        ELSIF o.module<>'' AND o.module NOT IN ('rental.basic','finance.basic','inventory.basic','finance.advanced') THEN RAISE EXCEPTION 'invalid module'; END IF;
        IF o.kind='plan' AND (o.module='' OR NOT payload?'price' OR o.duration<1 OR o.unit='' OR
             o.duration * (CASE o.unit WHEN 'year' THEN 365 WHEN 'month' THEN 31 WHEN 'week' THEN 7 ELSE 1 END) > 3660
             OR o.tier<>'' AND NOT EXISTS(SELECT FROM umnia_management.offers WHERE kind='level' AND code=o.tier AND enabled))
          OR o.kind IN ('discount','voucher') AND (o.percent<1 OR o.starts IS NULL OR o.ends IS NULL OR o.ends<o.starts OR o.kind='voucher' AND o.quota<1)
          OR o.kind IN ('bank','qris') AND (length(btrim(o.destination))<3 OR o.webhook<>'' AND o.webhook !~ '^https://[a-zA-Z0-9.-]+/[a-zA-Z0-9._/-]+$'
            OR o.callback<>'' AND o.callback !~ '^https://[a-zA-Z0-9.-]+/[a-zA-Z0-9._/-]+$')
        THEN RAISE EXCEPTION 'invalid offer'; END IF;
    ELSIF op='toggle_offer' THEN
        UPDATE umnia_management.offers SET enabled=NOT enabled,updated=clock_timestamp()
            WHERE id=item_id AND updated=(payload->>'updated')::timestamptz;
        IF NOT FOUND THEN RETURN '{"ok":false}'; END IF;
    ELSIF op='set_vip' THEN
        PERFORM FROM public.identity_subjects WHERE id=subject_id;
        IF NOT FOUND THEN RETURN '{"ok":false}'; END IF;
        SELECT to_jsonb(m) INTO old_vip FROM umnia_management.members m WHERE subject=subject_id;
        SELECT request_id::text INTO revision FROM umnia_management.vip_changes
            WHERE subject=subject_id ORDER BY changed_at DESC LIMIT 1;
        IF coalesce(revision,'initial') IS DISTINCT FROM payload->>'revision' THEN RETURN '{"ok":false}'; END IF;
        IF payload->>'tier'='' THEN
            DELETE FROM umnia_management.members WHERE subject=subject_id;
        ELSE
            IF NOT EXISTS(SELECT FROM umnia_management.offers WHERE kind='level' AND code=payload->>'tier' AND enabled)
                OR (payload->>'ends')::date<current_date THEN RETURN '{"ok":false}'; END IF;
            INSERT INTO umnia_management.members(subject,tier,valid_until) VALUES(subject_id,payload->>'tier',(payload->>'ends')::date)
                ON CONFLICT(subject) DO UPDATE SET tier=excluded.tier,valid_until=excluded.valid_until,updated=clock_timestamp();
        END IF;
        INSERT INTO umnia_management.vip_changes(request_id,subject,previous,assigned)
            VALUES (rid,subject_id,old_vip,(SELECT to_jsonb(m) FROM umnia_management.members m WHERE subject=subject_id));
    ELSIF op IN ('quote','pay','trial') THEN
        PERFORM FROM public.workspaces WHERE id=ws AND owner_subject_id=subject_id FOR UPDATE;
        IF NOT FOUND THEN RETURN '{"ok":false}'; END IF;
        SELECT m.tier INTO tier_code FROM umnia_management.members m JOIN umnia_management.offers l
            ON l.kind='level' AND l.code=m.tier AND l.enabled WHERE m.subject=subject_id AND m.valid_until>=current_date;
        SELECT * INTO o FROM umnia_management.offers WHERE kind='plan' AND enabled AND id=item_id;
        IF NOT FOUND OR o.tier<>'' AND o.tier IS DISTINCT FROM tier_code THEN RETURN '{"ok":false}'; END IF;
        -- Do not let a second order, a manual payment or a trial race a
        -- pending bundle. Approval marks its own order approved before repricing.
        IF EXISTS(SELECT FROM umnia_management.subscription_orders s
            CROSS JOIN LATERAL jsonb_to_recordset(s.payment->'lines') x(module text,owned boolean)
            WHERE s.workspace=ws AND s.status='pending' AND NOT x.owned
              AND (x.module=o.module OR x.module LIKE 'finance.%' AND o.module LIKE 'finance.%'))
        THEN RETURN '{"ok":false}'; END IF;
        IF o.module IN ('finance.basic','finance.advanced') THEN
            SELECT i.module_id INTO previous FROM public.module_installations i
              WHERE i.workspace_id=ws AND i.status='active' AND i.module_id IN ('finance.basic','finance.advanced')
                AND i.module_id<>o.module AND i.version='0.1.0';
            IF EXISTS(SELECT FROM public.module_installations WHERE workspace_id=ws AND module_id=o.module
                       AND (version<>'0.1.0' OR previous IS NOT NULL AND status='active'))
               OR EXISTS(SELECT FROM umnia_management.subscription_orders WHERE workspace=ws AND status='pending'
                       AND module IN ('finance.basic','finance.advanced'))
               OR EXISTS(SELECT FROM umnia_management.trials WHERE workspace=ws AND module<>o.module
                       AND module IN ('finance.basic','finance.advanced') AND valid_until>now())
               OR EXISTS(SELECT FROM umnia_management.open_periods WHERE workspace=ws AND module<>o.module
                       AND module IN ('finance.basic','finance.advanced') AND valid_until>now()
                       AND module IS DISTINCT FROM previous)
            THEN RETURN '{"ok":false}'; END IF;
        END IF;
        IF EXISTS (SELECT FROM umnia_management.controls WHERE blocked AND
                ((target=ws AND module IN (o.module,previous)) OR (target=subject_id AND module='')))
            OR EXISTS (SELECT FROM public.module_registry r JOIN public.module_installations i
                ON i.workspace_id=ws AND i.status='active' AND i.module_id<>o.module AND i.module_id IS DISTINCT FROM previous
                JOIN public.module_registry alt ON (alt.module_id,alt.version)=(i.module_id,i.version)
                WHERE r.module_id=o.module AND r.version='0.1.0' AND
                    (r.manifest->'conflicts' ? i.module_id OR alt.manifest->'conflicts' ? o.module
                      OR r.manifest->>'exclusive_group'=alt.manifest->>'exclusive_group'))
            THEN RETURN '{"ok":false}'; END IF;
        SELECT source INTO origin FROM public.module_entitlements WHERE workspace_id=ws AND module_id=o.module;
        IF origin IS NOT NULL AND origin<>'subscription' THEN RETURN '{"ok":false}'; END IF;
        IF op='trial' THEN
            IF o.trial_days=0 OR origin IS NOT NULL OR previous IS NOT NULL
                OR EXISTS(SELECT FROM public.module_installations WHERE workspace_id=ws AND module_id=o.module)
                OR NOT app.has_permission(ws,subject_id,'manage_modules')
                OR EXISTS(SELECT FROM umnia_management.paid_periods WHERE workspace=ws AND module=o.module)
                OR EXISTS(SELECT FROM umnia_management.subscription_orders WHERE workspace=ws AND module=o.module AND status='pending')
            THEN RETURN '{"ok":false}'; END IF;
            INSERT INTO umnia_management.trials(workspace,module,subject,offer,valid_from,valid_until)
                VALUES(ws,o.module,subject_id,o.id,now(),now()+make_interval(days=>o.trial_days));
            INSERT INTO public.module_entitlements(workspace_id,module_id,version,granted_by,source,reason)
                VALUES(ws,o.module,'0.1.0','trial:'||subject_id,'subscription','Owner started a free trial');
            RETURN '{"status":"started"}';
        END IF;
        SELECT * INTO ch FROM umnia_management.offers WHERE kind IN ('bank','qris') AND enabled AND id=(payload->>'channel')::uuid;
        IF NOT FOUND THEN RETURN '{"ok":false}'; END IF;
        IF payload?'promo' THEN
            SELECT * INTO p FROM umnia_management.offers WHERE kind IN ('discount','voucher') AND enabled AND id=(payload->>'promo')::uuid
                AND current_date BETWEEN starts AND ends AND module IN ('',o.module);
            IF NOT FOUND OR p.kind='voucher' AND (SELECT count(*) FROM umnia_management.receipts WHERE promo->>'id'=p.id::text)>=p.quota
                THEN RETURN '{"ok":false}'; END IF;
        END IF;
        IF o.module='bundle.basic' THEN
            -- Reprice under the same workspace lock at preview, checkout and approval.
            due:=0;
            FOR part IN SELECT key AS module,value::bigint AS price FROM jsonb_each_text(o.items::jsonb) ORDER BY key LOOP
                SELECT EXISTS(SELECT FROM public.module_entitlements e WHERE e.workspace_id=ws AND e.module_id=part.module
                    AND (e.source<>'subscription' OR umnia_management.current_access(ws,part.module)))
                    INTO owned;
                IF NOT owned AND (
                    EXISTS(SELECT FROM umnia_management.controls WHERE target=ws AND module=part.module AND blocked)
                    OR EXISTS(SELECT FROM umnia_management.open_periods WHERE workspace=ws AND module=part.module AND valid_until>now())
                    OR EXISTS(SELECT FROM umnia_management.subscription_orders WHERE workspace=ws AND status='pending'
                        AND (module=part.module OR module LIKE 'finance.%' AND part.module LIKE 'finance.%'))
                    OR EXISTS(SELECT FROM public.module_entitlements e WHERE e.workspace_id=ws AND e.module_id=part.module AND e.version<>'0.1.0')
                    OR NOT EXISTS(SELECT FROM public.module_registry WHERE module_id=part.module AND version='0.1.0')
                    OR EXISTS(SELECT FROM public.module_registry r JOIN public.module_installations i
                        ON i.workspace_id=ws AND i.status='active' AND i.module_id<>part.module
                        JOIN public.module_registry alt ON (alt.module_id,alt.version)=(i.module_id,i.version)
                        WHERE r.module_id=part.module AND r.version='0.1.0' AND
                         (r.manifest->'conflicts' ? i.module_id OR alt.manifest->'conflicts' ? part.module
                          OR r.manifest->>'exclusive_group'=alt.manifest->>'exclusive_group'))
                    OR part.module LIKE 'finance.%' AND EXISTS(SELECT FROM public.module_entitlements e
                       WHERE e.workspace_id=ws AND e.module_id<>part.module AND e.module_id LIKE 'finance.%'
                         AND umnia_management.current_access(ws,e.module_id)))
                THEN RETURN '{"ok":false}'; END IF;
                line_due:=CASE WHEN owned THEN 0 ELSE round(part.price*(100-coalesce(p.percent,0))/100.0) END;
                IF NOT owned AND part.module LIKE 'finance.%' THEN
                    carried:=umnia_management.finance_credit(ws);
                    applied:=least(line_due,carried);
                    line_due:=line_due-applied;
                    IF applied>0 THEN
                        breakdown:=jsonb_build_object('credit',0,'carried',carried,'applied',applied,'remaining',carried-applied);
                    END IF;
                END IF;
                due:=due+line_due;
                lines:=lines||jsonb_build_object('module',part.module,'version','0.1.0','price',part.price,'owned',owned,'amount',line_due);
            END LOOP;
            IF NOT lines @> '[{"owned":false}]' THEN RETURN '{"ok":false}'; END IF;
            start_at:=now();
            revision:=md5(jsonb_build_array(ws,subject_id,o.id,ch.id,p.id,lines,breakdown)::text);
        ELSE
            due:=round(o.price*(100-coalesce(p.percent,0))/100.0);
            SELECT max(valid_until) INTO period_end FROM umnia_management.open_periods WHERE workspace=ws AND module=o.module;
            period_end:=greatest(period_end,(SELECT valid_until FROM umnia_management.trials WHERE workspace=ws AND module=o.module));
            start_at:=greatest(now(),period_end);
            revision:=md5(jsonb_build_array(ws,subject_id,o.id,ch.id,p.id,period_end AT TIME ZONE 'UTC')::text);
            IF o.module IN ('finance.basic','finance.advanced') THEN
                carried:=umnia_management.finance_credit(ws);
                IF previous IS NOT NULL THEN
                    -- Only an owner order can replace an active edition. At review
                    -- re-use its pricing instant, never a client-supplied credit.
                    IF op='pay' THEN
                        SELECT EXISTS(SELECT FROM umnia_management.subscription_orders
                            WHERE workspace=ws AND decision_id=rid AND status='approved' AND subject=subject_id
                              AND payment->>'revision'=payload->>'revision' AND payment->>'previous'=previous) INTO approved;
                        IF NOT approved THEN RETURN '{"ok":false}'; END IF;
                    END IF;
                    IF NOT EXISTS (SELECT FROM public.module_entitlements WHERE workspace_id=ws AND module_id=previous
                           AND version='0.1.0' AND source='subscription')
                        OR period_end>now() OR NOT app.is_member(ws,subject_id)
                        OR NOT app.has_permission(ws,subject_id,'manage_modules')
                        OR EXISTS (SELECT FROM public.module_installations i JOIN public.module_registry m USING(module_id,version)
                            CROSS JOIN LATERAL jsonb_array_elements(m.manifest->'requires') req
                            JOIN public.module_registry old ON old.module_id=previous AND old.version='0.1.0'
                            JOIN public.module_registry next ON next.module_id=o.module AND next.version='0.1.0'
                            WHERE i.workspace_id=ws AND i.status='active' AND i.module_id<>previous
                              AND NOT coalesce((req->>'optional')::boolean,false)
                              AND old.manifest->'provides' ? (req->>'capability')
                              AND NOT next.manifest->'provides' ? (req->>'capability'))
                    THEN RETURN '{"ok":false}'; END IF;
                    -- The first eight revision digits bind the quote to a server second.
                    IF payload?'revision' THEN
                        IF payload->>'revision' !~ '^[0-9a-f]{32}$' THEN RETURN '{"ok":false}'; END IF;
                        priced_at:=to_timestamp(('x'||left(payload->>'revision',8))::bit(32)::bigint);
                        IF priced_at>now() OR priced_at<now()-interval '15 minutes'
                        THEN RETURN '{"ok":false}'; END IF;
                    ELSE priced_at:=date_trunc('second',now());
                    END IF;
                    SELECT array_agg(id ORDER BY id),coalesce(round(sum(
                        (amount+coalesce((plan->>'applied')::bigint,0))::numeric *
                        extract(epoch FROM valid_until-greatest(priced_at,valid_from)) /
                        extract(epoch FROM valid_until-valid_from))),0),min(valid_until)
                    INTO old_ids,credit,first_expiry FROM umnia_management.open_periods
                    WHERE workspace=ws AND module=previous AND valid_until>priced_at;
                    IF EXISTS (SELECT FROM umnia_management.open_periods
                        WHERE id=ANY(old_ids) AND (valid_until<=now() OR paid_at>=priced_at+interval '1 second'))
                    THEN RETURN '{"ok":false}'; END IF;
                    revision:=to_hex(extract(epoch FROM priced_at)::bigint)||
                        left(md5(jsonb_build_array(revision,previous,old_ids,credit,carried,due,priced_at)::text),24);
                ELSIF carried>0 THEN
                    revision:=md5(jsonb_build_array(revision,carried,due)::text);
                END IF;
                IF previous IS NOT NULL OR carried>0 THEN
                    applied:=least(due,credit+carried);
                    breakdown:=jsonb_strip_nulls(jsonb_build_object('previous',previous,'credit',credit,
                        'carried',carried,'applied',applied,'remaining',carried+credit-applied,
                        'quote_until',CASE WHEN previous IS NOT NULL THEN least(first_expiry,priced_at+interval '15 minutes') END));
                    due:=due-applied;
                END IF;
            END IF;
        END IF;
        end_at:=start_at+(o.duration::text||' '||o.unit)::interval;
        IF EXISTS (SELECT FROM umnia_management.subscription_orders WHERE workspace=ws AND module=o.module AND status='pending')
            THEN RETURN '{"ok":false}'; END IF;
        IF op='quote' THEN
            IF o.module='bundle.basic' THEN breakdown:=breakdown||jsonb_build_object('lines',lines::text); END IF;
            RETURN jsonb_build_object('records',jsonb_build_array(jsonb_build_object(
                'revision',revision,'amount',due,'valid_from',start_at,'valid_until',end_at,'module',o.module)||breakdown));
        END IF;
        IF revision IS DISTINCT FROM payload->>'revision' OR due IS DISTINCT FROM (payload->>'amount')::bigint THEN RETURN '{"ok":false}'; END IF;
        IF o.module='bundle.basic' THEN
            breakdown:=breakdown||jsonb_build_object('lines',lines);
            INSERT INTO public.module_entitlements(workspace_id,module_id,version,granted_by,source,reason)
                SELECT ws,x.module,'0.1.0','admin:'||rid,'subscription',explanation
                FROM jsonb_to_recordset(lines) x(module text,owned boolean)
                WHERE NOT x.owned AND NOT EXISTS(SELECT FROM public.module_entitlements e
                    WHERE e.workspace_id=ws AND e.module_id=x.module);
        ELSIF origin IS NULL THEN
            INSERT INTO public.module_entitlements(workspace_id,module_id,version,granted_by,source,reason)
                VALUES(ws,o.module,'0.1.0','admin:'||rid,'subscription',explanation);
        END IF;
        INSERT INTO umnia_management.receipts(id,subject,workspace,module,reference,amount,valid_from,valid_until,plan,promo,channel)
            VALUES(rid,subject_id,ws,o.module,upper(btrim(payload->>'reference')),due,start_at,end_at,to_jsonb(o)||breakdown,
                CASE WHEN p.id IS NOT NULL THEN to_jsonb(p) END,to_jsonb(ch));
        IF previous IS NOT NULL THEN
            INSERT INTO umnia_management.edition_credits(original,replacement) SELECT unnest(old_ids),rid;
            UPDATE public.module_installations SET status='inactive',deactivated_at=now(),updated_at=now()
              WHERE workspace_id=ws AND module_id=previous AND status='active';
            IF NOT FOUND THEN RAISE EXCEPTION 'source changed'; END IF;
            INSERT INTO public.module_installations(workspace_id,module_id,version,status,activated_by,activated_at,updated_at)
              VALUES(ws,o.module,'0.1.0','active',subject_id,now(),now())
              ON CONFLICT(workspace_id,module_id) DO UPDATE SET status='active',activated_by=subject_id,
                activated_at=now(),deactivated_at=NULL,updated_at=now();
        END IF;
    ELSE RAISE EXCEPTION 'invalid operation'; END IF;
    RETURN '{"ok":true}';
EXCEPTION WHEN integrity_constraint_violation OR data_exception OR raise_exception THEN RETURN '{"ok":false}';
END
$shop$;
GRANT DELETE ON umnia_management.members TO umnia_management_exec;
REVOKE ALL ON FUNCTION umnia_management.commerce(text,jsonb,uuid,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION umnia_management.commerce(text,jsonb,uuid,uuid,text) TO umnia_management_exec;
-- The owner can request review but cannot choose a subject, post a receipt or activate a module.
CREATE OR REPLACE FUNCTION app.owner_subscription(ws uuid, op text, payload jsonb) RETURNS jsonb
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp SET timezone='Asia/Jakarta' AS $owner$
DECLARE
    uid uuid:=nullif(current_setting('app.current_subject_id',true),'')::uuid;
    tier_code text;
    skip_rows int;
    plans jsonb;
    orders jsonb;
    history jsonb;
    quote jsonb;
    payment jsonb;
    promo_id uuid;
    ref text:=upper(btrim(payload->>'reference'));
    purchase umnia_management.subscription_orders%ROWTYPE;
BEGIN
    IF uid IS NULL OR ws IS NULL OR ws IS DISTINCT FROM nullif(current_setting('app.current_workspace_id',true),'')::uuid
        OR NOT app.is_member(ws,uid) OR NOT EXISTS (SELECT FROM public.workspaces WHERE id=ws AND owner_subject_id=uid)
        OR EXISTS (SELECT FROM umnia_management.controls WHERE target=uid AND module='' AND blocked)
        OR jsonb_typeof(payload) IS DISTINCT FROM 'object'
    THEN RETURN '{"ok":false}'; END IF;
    IF op='trial' THEN
        IF payload-'id'<>'{}' OR payload->>'id' IS NULL THEN RETURN '{"ok":false}'; END IF;
        RETURN umnia_management.commerce('trial',payload||jsonb_build_object('workspace',ws),uid,NULL,'');
    END IF;
    IF op='cancel' THEN
        IF payload-'id'<>'{}' THEN RETURN '{"ok":false}'; END IF;
        PERFORM pg_advisory_xact_lock(810041228);
        UPDATE umnia_management.subscription_orders SET status='cancelled'
          WHERE id=(payload->>'id')::uuid AND subject=uid AND workspace=ws AND status='pending'
            AND module IN ('finance.basic','finance.advanced','bundle.basic');
        IF NOT FOUND THEN RETURN '{"ok":false}'; END IF;
        RETURN '{"status":"cancelled"}';
    END IF;
    IF op='catalog' THEN
        skip_rows:=(coalesce((payload->>'page')::int,1)-1)*10;
        IF skip_rows NOT BETWEEN 0 AND 9999990 OR payload-'page'<>'{}' THEN RETURN '{"ok":false}'; END IF;
        SELECT m.tier INTO tier_code FROM umnia_management.members m JOIN umnia_management.offers l
            ON l.kind='level' AND l.code=m.tier AND l.enabled WHERE m.subject=uid AND m.valid_until>=current_date;
        SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.module,x.id),'[]') INTO plans FROM (
            SELECT o.id,o.label,o.module,o.price,o.duration,o.unit,o.tier,o.items,
                CASE WHEN o.trial_days>0 AND app.has_permission(ws,uid,'manage_modules')
                  AND NOT EXISTS(SELECT FROM public.module_entitlements e WHERE e.workspace_id=ws AND e.module_id=o.module)
                  AND NOT EXISTS(SELECT FROM public.module_installations i WHERE i.workspace_id=ws AND
                      (i.module_id=o.module OR o.module LIKE 'finance.%' AND i.module_id LIKE 'finance.%' AND i.status='active'))
                  AND NOT EXISTS(SELECT FROM umnia_management.trials t WHERE t.workspace=ws
                      AND o.module LIKE 'finance.%' AND t.module LIKE 'finance.%' AND t.valid_until>now())
                  AND NOT EXISTS(SELECT FROM umnia_management.open_periods r WHERE r.workspace=ws
                      AND o.module LIKE 'finance.%' AND r.module LIKE 'finance.%' AND r.valid_until>now())
                  AND NOT EXISTS(SELECT FROM umnia_management.trials t WHERE t.workspace=ws AND t.module=o.module)
                  AND NOT EXISTS(SELECT FROM umnia_management.paid_periods r WHERE r.workspace=ws AND r.module=o.module)
                  AND NOT EXISTS(SELECT FROM umnia_management.subscription_orders s WHERE s.workspace=ws AND s.status='pending'
                      AND (s.module=o.module OR s.module LIKE 'finance.%' AND o.module LIKE 'finance.%'
                        OR EXISTS(SELECT FROM jsonb_to_recordset(s.payment->'lines') x(module text,owned boolean)
                          WHERE NOT x.owned AND (x.module=o.module OR x.module LIKE 'finance.%' AND o.module LIKE 'finance.%'))))
                  THEN o.trial_days ELSE 0 END AS trial_days
            FROM umnia_management.offers o
            WHERE o.kind='plan' AND o.enabled AND (o.tier='' OR o.tier=tier_code)
                AND NOT EXISTS (SELECT FROM public.module_entitlements e WHERE e.workspace_id=ws AND e.module_id=o.module AND e.source<>'subscription')
                AND NOT EXISTS (SELECT FROM umnia_management.controls c WHERE c.target=ws AND c.module=o.module AND c.blocked)
            ORDER BY o.module,o.id LIMIT 11 OFFSET skip_rows
        ) x;
        SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.paid_at DESC,x.reference),'[]') INTO history FROM (
            SELECT r.reference,r.amount,r.module,r.paid_at,r.valid_from,r.valid_until,r.plan->'lines' AS lines,
                r.plan->>'previous' AS previous,r.plan->>'applied' AS applied,r.plan->>'remaining' AS remaining,
                EXISTS(SELECT FROM umnia_management.edition_credits x WHERE x.original=r.id) AS replaced,r.plan->>'code' AS code,
                r.channel->>'label' AS destination FROM umnia_management.receipts r
            WHERE r.workspace=ws AND r.subject=uid ORDER BY r.paid_at DESC,r.reference LIMIT 11 OFFSET skip_rows
        ) x;
        SELECT coalesce(jsonb_agg(to_jsonb(x) ORDER BY x.created_at DESC,x.id),'[]') INTO orders FROM (
            SELECT id,module,(r.payment->>'amount')::bigint AS amount,reference,created_at,status,r.payment->>'quote_until' AS quote_until,r.payment->'lines' AS lines
            FROM umnia_management.subscription_orders r WHERE workspace=ws AND subject=uid
            ORDER BY created_at DESC,id LIMIT 11 OFFSET skip_rows
        ) x;
        RETURN jsonb_build_object('finance_credit',umnia_management.finance_credit(ws),'vip',coalesce(tier_code,''),'plans',plans-10,'receipts',history-10,'pending',orders-10,
            'more',greatest(jsonb_array_length(plans),jsonb_array_length(history),jsonb_array_length(orders))>10,
            'trials',coalesce((SELECT jsonb_agg(jsonb_build_object('module',t.module,'valid_until',t.valid_until) ORDER BY t.module)
                FROM umnia_management.trials t WHERE t.workspace=ws AND t.valid_until>now()),'[]'),
            'expiries',coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.module) FROM (
                SELECT module,max(valid_until) AS valid_until FROM umnia_management.open_periods
                WHERE workspace=ws AND subject=uid GROUP BY module) x),'[]'),
            'channels',coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'label',label,'kind',kind) ORDER BY code)
                FROM umnia_management.offers WHERE enabled AND kind IN ('bank','qris')),'[]'),
            'discounts',coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'label',label,'percent',percent,'module',module) ORDER BY code)
                FROM umnia_management.offers WHERE enabled AND kind='discount' AND current_date BETWEEN starts AND ends),'[]'));
    END IF;
    IF op IS NULL OR op NOT IN ('quote','checkout') OR payload ?& ARRAY['discount','voucher']
        OR payload - ARRAY['id','channel','discount','voucher','reference','revision','amount'] <> '{}'
    THEN RETURN '{"ok":false}'; END IF;
    IF payload?'voucher' OR payload?'discount' THEN
        IF payload?'voucher' THEN
            SELECT id INTO promo_id FROM umnia_management.offers WHERE kind='voucher' AND code=upper(btrim(payload->>'voucher'));
        ELSE
            SELECT id INTO promo_id FROM umnia_management.offers WHERE kind='discount' AND id=(payload->>'discount')::uuid;
        END IF;
        IF promo_id IS NULL THEN RETURN '{"ok":false}'; END IF;
    END IF;
    payment:=jsonb_strip_nulls(jsonb_build_object('workspace',ws,'id',(payload->>'id')::uuid,
        'channel',(payload->>'channel')::uuid,'promo',promo_id));
    IF op='checkout' THEN
        IF ref IS NULL OR ref !~ '^[A-Z0-9._/-]{3,80}$' THEN RETURN '{"ok":false}'; END IF;
        payment:=payment||jsonb_build_object('reference',ref,'revision',payload->>'revision','amount',payload->>'amount');
        PERFORM pg_advisory_xact_lock(810041228);
        SELECT * INTO purchase FROM umnia_management.subscription_orders r WHERE r.workspace=ws AND r.reference=ref;
        IF FOUND THEN
            IF purchase.subject<>uid OR purchase.payment-'lines'-'credit'-'previous'-'applied'-'remaining'-'quote_until'<>payment THEN RETURN '{"ok":false}'; END IF;
            RETURN jsonb_build_object('id',purchase.id,'status',purchase.status);
        END IF;
    END IF;
    quote:=umnia_management.commerce('quote',payment,uid,NULL,'')#>'{records,0}';
    IF quote IS NULL THEN RETURN '{"ok":false}'; END IF;
    IF op='quote' THEN
        IF quote?'lines' THEN quote:=quote||jsonb_build_object('lines',(quote->>'lines')::jsonb); END IF;
        RETURN quote||jsonb_build_object(
            'destination',(SELECT destination FROM umnia_management.offers WHERE id=(payment->>'channel')::uuid),
            'code',(SELECT code FROM umnia_management.offers WHERE id=(payment->>'id')::uuid));
    END IF;
    IF quote->>'revision' IS DISTINCT FROM payment->>'revision' OR quote->>'amount' IS DISTINCT FROM payment->>'amount'
        OR EXISTS (SELECT FROM umnia_management.receipts WHERE workspace=ws AND reference=ref)
    THEN RETURN '{"ok":false}'; END IF;
    IF quote?'lines' THEN
        payment:=payment||jsonb_build_object('lines',(quote->>'lines')::jsonb);
    END IF;
    IF quote?'applied' THEN
        payment:=payment||jsonb_strip_nulls(jsonb_build_object('previous',quote->>'previous','credit',quote->'credit',
            'applied',quote->'applied','remaining',quote->'remaining','quote_until',quote->'quote_until'));
    END IF;
    INSERT INTO umnia_management.subscription_orders(subject,workspace,module,reference,payment)
        VALUES(uid,ws,quote->>'module',ref,payment) RETURNING * INTO purchase;
    RETURN jsonb_build_object('id',purchase.id,'status',purchase.status);
EXCEPTION WHEN integrity_constraint_violation OR data_exception THEN RETURN '{"ok":false}';
END
$owner$;
ALTER FUNCTION app.owner_subscription(uuid,text,jsonb) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION app.owner_subscription(uuid,text,jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.owner_subscription(uuid,text,jsonb) TO umnia_business;

CREATE OR REPLACE FUNCTION umnia_management.module_allowed(ws uuid, app_id text) RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $allowed$
    SELECT ws=NULLIF(current_setting('app.current_workspace_id',true),'')::uuid
        AND app_id<>'' AND umnia_management.current_access(ws,app_id) AND NOT EXISTS (SELECT FROM umnia_management.controls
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

-- One owner-managed, read-only grant per business. Runtime callers can only
-- use the narrow functions below. No login sessions or raw keys in this table.
CREATE TABLE IF NOT EXISTS umnia_management.module_keys (
    workspace uuid PRIMARY KEY REFERENCES public.workspaces(id),
    issuer uuid NOT NULL REFERENCES public.identity_subjects(id),
    revision uuid NOT NULL DEFAULT gen_random_uuid(),
    digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
    expires_at timestamptz NOT NULL,
    bucket timestamptz,
    requests integer NOT NULL DEFAULT 0 CHECK (requests BETWEEN 0 AND 60)
);
REVOKE ALL ON umnia_management.module_keys FROM PUBLIC,umnia_business,umnia_management;
GRANT SELECT,INSERT,UPDATE,DELETE ON umnia_management.module_keys TO umnia_management_exec;

CREATE OR REPLACE FUNCTION app.owner_module_key(ws uuid, op text, expected uuid, fingerprint text, days integer)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $key$
DECLARE
    uid uuid:=nullif(current_setting('app.current_subject_id',true),'')::uuid;
    k umnia_management.module_keys%ROWTYPE;
BEGIN
    IF ws IS NULL OR uid IS NULL OR ws IS DISTINCT FROM nullif(current_setting('app.current_workspace_id',true),'')::uuid
        OR NOT app.is_member(ws,uid) OR NOT EXISTS(SELECT FROM public.workspaces WHERE id=ws AND owner_subject_id=uid)
    THEN RETURN NULL; END IF;
    -- Sessions may predate the optional management installation.
    INSERT INTO umnia_management.controls(target,module) VALUES(uid,'') ON CONFLICT DO NOTHING;
    IF NOT EXISTS(SELECT FROM umnia_management.controls WHERE target=uid AND module='' AND NOT blocked FOR SHARE)
    THEN RETURN NULL; END IF;
    SELECT * INTO k FROM umnia_management.module_keys WHERE workspace=ws FOR UPDATE;
    IF op='status' THEN
        IF NOT FOUND THEN RETURN '{}'; END IF;
    ELSIF op='revoke' AND expected=k.revision THEN
        DELETE FROM umnia_management.module_keys WHERE workspace=ws;
        RETURN '{}';
    ELSIF ((op='issue' AND expected IS NULL AND k.revision IS NULL) OR (op='rotate' AND expected=k.revision))
          AND days IN (7,30,90) AND fingerprint IS NOT NULL THEN
        IF op='rotate' THEN DELETE FROM umnia_management.module_keys WHERE workspace=ws; END IF;
        INSERT INTO umnia_management.module_keys(workspace,issuer,digest,expires_at)
        VALUES(ws,uid,fingerprint,clock_timestamp()+days*interval '24 hours')
        ON CONFLICT(workspace) DO NOTHING RETURNING * INTO k;
        IF NOT FOUND THEN RETURN NULL; END IF;
    ELSE RETURN NULL;
    END IF;
    RETURN jsonb_build_object('revision',k.revision,'expires_at',k.expires_at,'active',k.expires_at>clock_timestamp());
END
$key$;
ALTER FUNCTION app.owner_module_key(uuid,text,uuid,text,integer) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION app.owner_module_key(uuid,text,uuid,text,integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.owner_module_key(uuid,text,uuid,text,integer) TO umnia_business;

-- A key never substitutes for a subject/session. Share the module control and
-- subscription predicate used by RLS, then project only the two public fields.
CREATE OR REPLACE FUNCTION app.external_modules(ws uuid, fingerprint text)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $read$
DECLARE
    k umnia_management.module_keys%ROWTYPE;
    minute_start timestamptz;
BEGIN
    IF ws IS NULL OR ws IS DISTINCT FROM nullif(current_setting('app.current_workspace_id',true),'')::uuid
    THEN RETURN NULL; END IF;
    SELECT * INTO k FROM umnia_management.module_keys WHERE workspace=ws AND digest=fingerprint FOR UPDATE;
    IF NOT FOUND OR k.expires_at<=clock_timestamp()
        OR NOT EXISTS(SELECT FROM public.workspaces WHERE id=ws AND owner_subject_id=k.issuer)
        OR NOT app.has_permission(ws,k.issuer,'view_workspace')
        OR NOT EXISTS(SELECT FROM umnia_management.controls WHERE target=k.issuer AND module='' AND NOT blocked)
    THEN RETURN NULL; END IF;
    minute_start:=date_trunc('minute',clock_timestamp());
    IF k.bucket=minute_start AND k.requests>=60 THEN RETURN '{"limited":true}'; END IF;
    UPDATE umnia_management.module_keys SET bucket=minute_start,
        requests=CASE WHEN bucket=minute_start THEN requests+1 ELSE 1 END WHERE workspace=ws;
    RETURN jsonb_build_object('modules',coalesce((
        SELECT jsonb_agg(jsonb_build_object('module_id',i.module_id,'status',i.status) ORDER BY i.module_id)
        FROM public.module_installations i JOIN public.module_entitlements e USING(workspace_id,module_id,version)
        WHERE i.workspace_id=ws AND i.status='active' AND umnia_management.module_allowed(ws,i.module_id)
    ),'[]'::jsonb));
END
$read$;
ALTER FUNCTION app.external_modules(uuid,text) OWNER TO umnia_management_exec;
REVOKE ALL ON FUNCTION app.external_modules(uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.external_modules(uuid,text) TO umnia_business;

-- Preserve historical SELECT for stock exclusivity and customer deposit
-- totals. Serialize writes with pauses, including privileged writer routines.
CREATE OR REPLACE FUNCTION umnia_management.check_write() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $write$
DECLARE ws uuid := CASE WHEN TG_OP='DELETE' THEN OLD.workspace_id ELSE NEW.workspace_id END;
    required_module text:=TG_ARGV[0];
BEGIN
    IF current_setting('transaction_isolation') <> 'read committed'
        OR (TG_OP='UPDATE' AND OLD.workspace_id<>NEW.workspace_id) THEN
        RAISE EXCEPTION 'unsafe module write' USING ERRCODE='42501';
    END IF;
    PERFORM FROM public.workspaces WHERE id=ws FOR UPDATE;
    IF NOT FOUND THEN RAISE EXCEPTION 'missing business' USING ERRCODE='42501'; END IF;
    IF required_module='finance.basic' AND EXISTS (SELECT FROM public.module_installations
        WHERE workspace_id=ws AND module_id='finance.advanced' AND status='active') THEN
        required_module:='finance.advanced';
    END IF;
    IF NOT umnia_management.current_access(ws,required_module) OR EXISTS (SELECT FROM umnia_management.controls
            WHERE target=ws AND module=required_module AND blocked) THEN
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
        ('rental.basic','physical_assets price_versions rental_contracts rental_agreed_prices rental_holds rental_late_fee_settings asset_component_rosters rental_custody rental_custody_sets rental_fixed_fee_snapshots rental_component_receipts rental_component_receipt_items rental_damage_assessments rental_exchanges asset_recoveries rental_loss_proposals rental_loss_decisions rental_bill_credits rental_document_profiles rental_collections'),
        ('finance.basic','rental_payment_proposals rental_payments rental_payment_reversal_proposals rental_payment_reversals customer_deposit_adjustments finance_expenses finance_budgets correction_evidence'),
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
            i.version,i.status,extract(epoch FROM i.updated_at),coalesce(c.revision,0))::text) AS version,
        greatest(i.updated_at,e.granted_at,(SELECT max(recorded_at) FROM umnia_management.audit
            WHERE target=w.id AND module=e.module_id AND outcome),
            (SELECT max(paid_at) FROM umnia_management.paid_periods WHERE workspace=w.id AND module=e.module_id)) AS updated,
        greatest((SELECT max(valid_until) FROM umnia_management.open_periods WHERE workspace=w.id AND module=e.module_id),
            (SELECT valid_until FROM umnia_management.trials WHERE workspace=w.id AND module=e.module_id)) AS expires
    FROM public.module_entitlements e JOIN public.workspaces w ON w.id=e.workspace_id
    LEFT JOIN public.module_installations i USING (workspace_id,module_id)
    LEFT JOIN umnia_management.controls c ON c.target=w.id AND c.module=e.module_id;
GRANT SELECT ON umnia_management.directory, umnia_management.applications TO umnia_management_exec;

-- Project only the approved AI fields. Keep audit details inaccessible to the broker and dispatcher.
DO $$ BEGIN
    IF row_security_active('public.audit_events') THEN
        RAISE EXCEPTION 'install as the bootstrap owner with complete audit visibility';
    END IF;
END $$;
CREATE OR REPLACE VIEW umnia_management.ai_meter WITH (security_barrier=true) AS
    SELECT workspace_id,created_at,id,entity_id,action,
        CASE WHEN details->>'service' IN ('managed','openai','deepseek') THEN details->>'service' ELSE 'unknown' END AS service,
        CASE WHEN jsonb_typeof(details->'model')='string' AND details->>'model' ~ '^[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}$'
                   AND details->>'model' !~* '^sk-' THEN details->>'model' ELSE 'unknown' END AS model,
        CASE WHEN action='ai_tokens_reported' AND jsonb_typeof(details->'input')='number'
                  AND jsonb_typeof(details->'output')='number' AND details->>'input' ~ '^[0-9]{1,10}$'
                  AND details->>'output' ~ '^[0-9]{1,10}$'
             THEN (details->>'input')::bigint+(details->>'output')::bigint END AS tokens
    FROM public.audit_events WHERE action IN ('ai_chat_requested','ai_sandbox_requested','ai_tokens_reported');
REVOKE ALL ON umnia_management.ai_meter FROM PUBLIC,umnia_management,umnia_business;
GRANT SELECT ON umnia_management.ai_meter TO umnia_management_exec;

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
    listing boolean := op IN ('list_users','list_apps','analytics');
    application boolean := op IN ('pause_module','resume_module');
    commercial boolean := op IN ('review_order','register_module','store','create_offer','toggle_offer','set_vip','quote','pay');
    prior umnia_management.audit%ROWTYPE;
    digest bytea := sha256(convert_to(request::text,'UTF8'));
    entries jsonb;
    today_wib date := (now() AT TIME ZONE 'Asia/Jakarta')::date;
    since_wib timestamptz;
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
        OR (commercial AND (request - ARRAY['action','actor','request_id','target','reason','payload'] <> '{}' OR NOT request?'payload'
           OR op NOT IN ('store','quote') AND length(explanation) NOT BETWEEN 3 AND 256))
        OR (op='analytics' AND (request - ARRAY['action','actor','request_id','days'] <> '{}'
            OR NOT request?'days' OR request->'days' NOT IN ('1'::jsonb,'7'::jsonb,'30'::jsonb,'90'::jsonb)))
        OR (NOT commercial AND op<>'analytics' AND request - ARRAY['action','actor','request_id','target','module','reason','search','page','version'] <> '{}'::jsonb)
        OR (listing AND (page_num NOT BETWEEN 1 AND 1000000 OR length(term)>128 OR dest IS NOT NULL OR app_id<>''))
        OR (NOT listing AND NOT commercial AND (dest IS NULL OR length(explanation) NOT BETWEEN 3 AND 256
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

    IF commercial THEN
        entries:=umnia_management.commerce(op,request->'payload',dest,rid,explanation);
        IF op IN ('store','quote') THEN RETURN entries; END IF;
        accepted:=(entries->>'ok')::boolean;
    ELSIF op='analytics' THEN
        -- Only fixed categories and counts cross the broker. One event belongs to one group.
        since_wib := (today_wib-((request->>'days')::int-1))::timestamp AT TIME ZONE 'Asia/Jakarta';
        WITH features(feature,category) AS (VALUES
            ('workspace_created','core'),('invite_created','core'),('invite_accepted','core'),
            ('staff_updated','core'),('module_activated','core'),('module_deactivated','core'),
            ('workspace_backup_restored','core'),('ai_settings_changed','core'),
            ('ai_chat_requested','ai'),('ai_sandbox_requested','ai'),
            ('customer_created','customer'),('customer_updated','customer'),('customer_deleted','customer'),
            ('catalog_item_created','catalog'),('catalog_item_updated','catalog'),('catalog_item_deleted','catalog'),
            ('asset_registered','catalog'),('asset_components_saved','catalog'),
            ('inventory_movement_posted','inventory.basic'),
            ('financing_recorded','finance.basic'),('financing_reversed','finance.basic'),
            ('finance_budget_set','finance.basic'),('expense_recorded','finance.basic'),('expense_reversed','finance.basic'),
            ('customer_deposit_adjusted','finance.basic'),('rental_payment_proposed','finance.basic'),
            ('rental_payment_posted','finance.basic'),('rental_payment_reversal_proposed','finance.basic'),
            ('rental_payment_reversal_posted','finance.basic'),
            ('correction_evidence_added','finance.basic'),('correction_evidence_publish_requested','finance.basic'),
            ('price_version_created','rental.basic'),('price_version_replaced','rental.basic'),
            ('price_version_removed','rental.basic'),('agreed_price_recorded','rental.basic'),
            ('hold_created','rental.basic'),('hold_released','rental.basic'),
            ('rental_contract_created','rental.basic'),('rental_handed_over','rental.basic'),
            ('rental_returned','rental.basic'),('rental_returned_damaged','rental.basic'),
            ('rental_loss_declared','rental.basic'),('rental_component_receipt_recorded','rental.basic'),
            ('rental_late_fee_settings_saved','rental.basic')
        ), counts AS (
            SELECT category,coalesce(feature,'') AS feature,
                (e.created_at AT TIME ZONE 'Asia/Jakarta')::date AS day,
                count(*) AS events,count(DISTINCT e.workspace_id) AS businesses,
                count(*) FILTER (WHERE f.category='ai') AS ai_requests
            FROM public.audit_events e JOIN features f ON e.action=f.feature
            WHERE e.created_at BETWEEN since_wib AND now()
            GROUP BY GROUPING SETS ((category),(category,feature),(day),())
        ), meter AS MATERIALIZED (
            SELECT * FROM umnia_management.ai_meter WHERE created_at BETWEEN since_wib AND now()
        ), reports AS (
            SELECT workspace_id,entity_id,max(tokens) AS tokens FROM meter
            WHERE action='ai_tokens_reported' GROUP BY workspace_id,entity_id HAVING count(*)=1
        ), models AS (
            SELECT m.service,m.model,count(*) AS requests,count(DISTINCT m.workspace_id) AS businesses,
                   count(r.tokens) AS reported,coalesce(sum(r.tokens),0)::text AS tokens
            FROM meter m LEFT JOIN reports r ON r.entity_id=m.id AND r.workspace_id=m.workspace_id
            WHERE m.action IN ('ai_chat_requested','ai_sandbox_requested')
            GROUP BY m.service,m.model ORDER BY requests DESC,m.service,m.model LIMIT 10
        ), payments AS (
            SELECT (paid_at AT TIME ZONE 'Asia/Jakarta')::date AS day,
                count(*) AS receipts,sum(amount)::text AS income
            FROM umnia_management.receipts WHERE paid_at BETWEEN since_wib AND now() GROUP BY day
        ), daily AS (
            SELECT today_wib-i AS day,coalesce(c.ai_requests,0) AS ai_requests,coalesce(c.events,0) AS events,coalesce(c.businesses,0) AS businesses,
                coalesce(p.receipts,0) AS receipts,coalesce(p.income,'0') AS income
            FROM generate_series(0,(request->>'days')::int-1) i
            LEFT JOIN counts c ON c.day=today_wib-i LEFT JOIN payments p ON p.day=today_wib-i
        )
        SELECT jsonb_build_object(
            'as_of',now(),
            'models',coalesce((SELECT jsonb_agg(m ORDER BY requests DESC,service,model) FROM models m),'[]'),
            'usage',coalesce((SELECT jsonb_agg(to_jsonb(c)-'day'-'ai_requests' ORDER BY events DESC,category,feature)
                FROM counts c WHERE category IS NOT NULL),'[]'),
            'businesses',(SELECT businesses FROM counts WHERE day IS NULL AND category IS NULL),
            'daily',(SELECT jsonb_agg(to_jsonb(d) ORDER BY day DESC) FROM daily d)
        ) INTO entries;
        accepted := true;
    ELSIF listing THEN
        IF op='list_users' THEN
            SELECT jsonb_agg(to_jsonb(d) || jsonb_build_object('vip_revision',coalesce((SELECT request_id::text FROM umnia_management.vip_changes WHERE subject=d.id ORDER BY changed_at DESC LIMIT 1),'initial'),'vip',(SELECT m.tier FROM umnia_management.members m JOIN umnia_management.offers l
                    ON l.kind='level' AND l.code=m.tier AND l.enabled WHERE subject=d.id AND valid_until>=(now() AT TIME ZONE 'Asia/Jakarta')::date),
                'pending_orders',(SELECT count(*) FROM umnia_management.subscription_orders WHERE subject=d.id AND status='pending'),
                'vip_until',(SELECT m.valid_until FROM umnia_management.members m WHERE subject=d.id),'sessions',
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
            IF op='suspend_user' THEN
                DELETE FROM umnia_management.module_keys WHERE issuer=dest;
            END IF;
        END IF;
    END IF;

    IF accepted AND NOT listing AND NOT commercial THEN
        INSERT INTO umnia_management.controls AS c(target,module,blocked,revision)
            VALUES(dest,app_id,op IN ('suspend_user','pause_module'),1)
        ON CONFLICT(target,module) DO UPDATE SET revision=c.revision+1,
            blocked=CASE WHEN op='revoke_sessions' THEN c.blocked ELSE excluded.blocked END;
    END IF;
    IF prior.request_id IS NULL THEN
        INSERT INTO umnia_management.audit(request_id,actor,action,target,module,reason,fingerprint,outcome)
            VALUES(rid,actor_id,op,dest,app_id,CASE WHEN listing THEN '' ELSE explanation END,digest,accepted);
    END IF;
    IF op='analytics' THEN
        RETURN entries;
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
