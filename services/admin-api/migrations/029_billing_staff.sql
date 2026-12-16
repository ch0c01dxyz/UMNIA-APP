RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- A billing-only principal never acquires owner access during activation or recovery.
ALTER TABLE admin_signin.enrollment_requests ADD COLUMN IF NOT EXISTS billing boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS admin_signin.billing_staff (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id) ON DELETE CASCADE
);
REVOKE ALL ON admin_signin.billing_staff FROM PUBLIC,umnia_admin_signin,umnia_admin_enrollment;

CREATE OR REPLACE FUNCTION admin_signin.authenticated_session(session_digest bytea) RETURNS uuid
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    version bigint;
BEGIN
    SELECT p.id,p.authorization_version INTO principal,version FROM admin_auth.principals p
        JOIN admin_auth.sessions s ON s.principal_id=p.id WHERE s.session_digest=$1 AND s.revoked_at IS NULL
        AND p.status='active' AND p.authorization_version=s.authorization_version FOR SHARE OF p;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM admin_auth.credentials c JOIN admin_signin.session_keys k ON k.credential_id=c.credential_id
        WHERE k.session_digest=$1 AND c.principal_id=principal AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL FOR SHARE OF c;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM admin_auth.sessions s WHERE s.session_digest=$1 AND s.principal_id=principal AND s.authorization_version=version
        AND s.revoked_at IS NULL FOR UPDATE;
    IF NOT FOUND OR NOT EXISTS (SELECT FROM admin_auth.sessions s WHERE s.session_digest=$1 AND s.revoked_at IS NULL
        AND s.idle_expires_at>clock_timestamp() AND s.expires_at>clock_timestamp()) THEN RETURN NULL; END IF;
    RETURN principal;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.whoami(session_digest bytea)
RETURNS TABLE(principal_id uuid,display_label text,platform_role text,expires_at timestamptz)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    deadline timestamptz;
    checked timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.authenticated_session($1);
    IF principal IS NULL THEN RETURN; END IF;
    checked := clock_timestamp();
    UPDATE admin_auth.sessions s SET idle_expires_at=least(s.expires_at,checked+interval '15 minutes')
        WHERE s.session_digest=$1 AND s.idle_expires_at>checked AND s.expires_at>checked RETURNING s.idle_expires_at INTO deadline;
    IF FOUND THEN RETURN QUERY SELECT p.id,p.display_label,CASE WHEN EXISTS (
        SELECT FROM admin_signin.billing_staff b WHERE b.principal_id=p.id)
        THEN 'BILLING_STAFF' ELSE p.platform_role END,deadline FROM admin_auth.principals p WHERE p.id=principal; END IF;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.logout(session_digest bytea,csrf_digest bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.authenticated_session($1);
    IF principal IS NULL THEN RETURN true; END IF;
    IF NOT EXISTS (SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2) THEN RETURN false; END IF;
    UPDATE admin_auth.sessions s SET revoked_at=clock_timestamp() WHERE s.session_digest=$1;
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (principal,principal,'admin_logout','success',gen_random_uuid());
    RETURN true;
END $$;

REVOKE ALL ON FUNCTION admin_signin.authenticated_session(bytea) FROM PUBLIC,umnia_admin_signin;

-- All existing privileged routines use this owner gate. Only whoami and
-- logout above accept billing sessions. The Go handler limits broker actions.
CREATE OR REPLACE FUNCTION admin_signin.lock_session(session_digest bytea) RETURNS uuid
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE actor uuid;
BEGIN
    actor:=admin_signin.authenticated_session($1);
    IF EXISTS (SELECT FROM admin_signin.billing_staff b WHERE b.principal_id=actor) THEN RETURN NULL; END IF;
    RETURN actor;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.is_password_key_session(session_digest bytea) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    RETURN EXISTS (SELECT FROM admin_signin.password_profiles WHERE principal_id=admin_signin.authenticated_session($1));
END $$;

CREATE OR REPLACE FUNCTION admin_signin.enrollment_requests(digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE actor uuid;
BEGIN
    PERFORM admin_signin.require_login();
    actor:=admin_signin.lock_session($1);
    IF actor IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT coalesce(jsonb_agg(jsonb_build_object('id',r.id,'login',r.login,'label',r.label,
        'expires_at',r.expires_at,'mine',r.requester=actor,'billing',r.billing) ORDER BY r.expires_at),'[]'::jsonb)
        FROM admin_signin.enrollment_requests r JOIN admin_auth.principals p ON p.id=r.requester
        WHERE p.status='active' AND p.authorization_version=r.requester_version AND r.expires_at>clock_timestamp());
END $$;

CREATE OR REPLACE FUNCTION admin_signin.change_enrollment_request(digest bytea,proof bytea,data jsonb)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    actor uuid;
    ver bigint;
    op text := data->>'action';
    request_id uuid;
    previous uuid;
    deadline timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    actor:=admin_signin.lock_session($1);
    IF actor IS NULL OR NOT EXISTS (SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2)
        OR op IS NULL OR op NOT IN ('create','edit','cancel') THEN RETURN false; END IF;
    SELECT authorization_version INTO STRICT ver FROM admin_auth.principals WHERE id=actor;
    IF data?'billing' AND jsonb_typeof(data->'billing')<>'boolean' THEN RETURN false; END IF;
    IF op<>'create' THEN
        IF coalesce(data->>'id','') !~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN RETURN false; END IF;
        previous:=(data->>'id')::uuid;
        SELECT id,expires_at INTO request_id,deadline FROM admin_signin.enrollment_requests WHERE id=previous
            AND requester=actor AND requester_version=ver FOR UPDATE;
        IF NOT FOUND OR deadline<=clock_timestamp() THEN RETURN false; END IF;
    END IF;
    IF op='cancel' THEN
        DELETE FROM admin_signin.enrollment_requests WHERE id=previous;
    ELSE
        IF jsonb_typeof(data->'login') IS DISTINCT FROM 'string' OR jsonb_typeof(data->'label') IS DISTINCT FROM 'string'
            OR (data->>'login') COLLATE "C" !~ '^[a-z][a-z0-9._-]{2,63}$'
            OR length(trim(data->>'label')) NOT BETWEEN 1 AND 128 OR data->>'label' ~ '[[:cntrl:]]'
            OR EXISTS (SELECT FROM admin_signin.password_profiles WHERE account_name=data->>'login')
        THEN RETURN false; END IF;
        DELETE FROM admin_signin.enrollment_requests r USING admin_auth.principals p WHERE p.id=r.requester
            AND r.id IS DISTINCT FROM previous AND (r.expires_at<=clock_timestamp() OR p.status<>'active' OR p.authorization_version<>r.requester_version);
        IF op='create' THEN
            INSERT INTO admin_signin.enrollment_requests(requester,requester_version,login,label,billing)
                VALUES(actor,ver,data->>'login',trim(data->>'label'),coalesce((data->>'billing')::boolean,false)) RETURNING id INTO request_id;
        ELSE
            -- Rotate the reference so a previously reviewed request cannot approve edited details.
            UPDATE admin_signin.enrollment_requests SET id=gen_random_uuid(),billing=coalesce((data->>'billing')::boolean,billing),login=data->>'login',label=trim(data->>'label')
                WHERE id=previous RETURNING id INTO STRICT request_id;
        END IF;
    END IF;
    INSERT INTO admin_auth.audit_events(actor_principal_id,action,outcome,correlation_id)
        VALUES(actor,'enrollment_request_'||op,'success',request_id);
    RETURN true;
EXCEPTION WHEN unique_violation THEN RETURN false;
END $$;

-- Only admin-enroll can consume a request. register_pending_u2f enforces its dedicated database login.
CREATE OR REPLACE FUNCTION admin_provision.accept_request(target uuid,label text,handle bytea,case_reason text,login text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE deadline timestamptz;
BEGIN
    LOCK TABLE admin_auth.principals IN SHARE ROW EXCLUSIVE MODE;
    SELECT r.expires_at INTO deadline FROM admin_signin.enrollment_requests r JOIN admin_auth.principals p ON p.id=r.requester
        WHERE r.id=$1 AND r.label=$2 AND r.login=$5
          AND p.status='active' AND p.authorization_version=r.requester_version
          AND NOT EXISTS (SELECT FROM admin_auth.principals WHERE id=$1)
        FOR SHARE OF p FOR UPDATE OF r;
    IF NOT FOUND OR deadline<=clock_timestamp() THEN RAISE EXCEPTION 'Enrollment request unavailable'; END IF;
    PERFORM admin_provision.register_pending_u2f($1,$2,$3,$4,$5);
    INSERT INTO admin_signin.billing_staff(principal_id)
        SELECT r.id FROM admin_signin.enrollment_requests r WHERE r.id=$1 AND r.billing;
    DELETE FROM admin_signin.enrollment_requests WHERE id=$1;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.console_settings(session_digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE principal uuid; result jsonb;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_session($1);
    IF principal IS NULL THEN RETURN NULL; END IF;
    SELECT coalesce(jsonb_object_agg(setting_key, setting_value), '{}'::jsonb)
      INTO result FROM admin_signin.console_settings;
    RETURN result || jsonb_build_object(
        'restore_case', (SELECT case_id FROM admin_issuance.current_restore),
        'activations', (SELECT count(*) FROM admin_issuance.activations),
        'pending_recoveries', (SELECT count(*) FROM admin_account_recovery.cases c JOIN admin_auth.principals p
            ON p.id=c.principal_id AND p.authorization_version=c.authorization_version WHERE p.status='disabled'),
        'admins', (SELECT jsonb_agg(jsonb_build_object('display_label', p.display_label,
            'id',p.id,'mine',p.id=principal,'version',p.authorization_version::text,
            'billing',EXISTS (SELECT FROM admin_signin.billing_staff b WHERE b.principal_id=p.id),
            'blocked',EXISTS (SELECT FROM admin_signin.account_blocks b WHERE b.principal_id=p.id),
            'status', p.status, 'credentials', (SELECT count(*) FROM admin_auth.credentials c
                WHERE c.principal_id=p.id AND c.revoked_at IS NULL AND c.verified_at IS NOT NULL),
            'created_at', p.created_at) ORDER BY p.created_at) FROM admin_auth.principals p),
        'operators', (SELECT jsonb_agg(jsonb_build_object('login',r.rolname,'label',l.label,'enabled',r.rolcanlogin,
            'role_id',r.oid::text,'eligible',r.eligible,'paused',r.paused,'can_pause',r.eligible AND NOT r.paused
            AND EXISTS (SELECT FROM admin_signin.loss_operators alt WHERE alt.eligible AND NOT alt.paused AND alt.oid<>r.oid))
            ORDER BY r.rolname) FROM admin_signin.loss_operators r
            LEFT JOIN admin_signin.recovery_labels l ON l.login=r.rolname AND l.role_id=r.oid));

END $$;
