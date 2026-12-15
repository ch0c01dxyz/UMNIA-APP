RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

CREATE TABLE IF NOT EXISTS admin_signin.enrollment_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    requester uuid NOT NULL REFERENCES admin_auth.principals(id),
    requester_version bigint NOT NULL,
    login text COLLATE "C" UNIQUE NOT NULL CHECK (login ~ '^[a-z][a-z0-9._-]{2,63}$'),
    label text NOT NULL CHECK (length(label) BETWEEN 1 AND 128 AND label !~ '[[:cntrl:]]'),
    expires_at timestamptz NOT NULL DEFAULT now()+interval '24 hours'
);
REVOKE ALL ON admin_signin.enrollment_requests FROM PUBLIC, umnia_admin_signin, umnia_admin_enrollment;

CREATE OR REPLACE FUNCTION admin_signin.enrollment_requests(digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE actor uuid;
BEGIN
    PERFORM admin_signin.require_login();
    actor:=admin_signin.lock_session($1);
    IF actor IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT coalesce(jsonb_agg(jsonb_build_object('id',r.id,'login',r.login,'label',r.label,
        'expires_at',r.expires_at,'mine',r.requester=actor) ORDER BY r.expires_at),'[]'::jsonb)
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
            INSERT INTO admin_signin.enrollment_requests(requester,requester_version,login,label)
                VALUES(actor,ver,data->>'login',trim(data->>'label')) RETURNING id INTO request_id;
        ELSE
            -- Rotate the reference so a previously reviewed request cannot approve edited details.
            UPDATE admin_signin.enrollment_requests SET id=gen_random_uuid(),login=data->>'login',label=trim(data->>'label')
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
    DELETE FROM admin_signin.enrollment_requests WHERE id=$1;
END $$;

REVOKE ALL ON FUNCTION admin_signin.enrollment_requests(bytea),admin_signin.change_enrollment_request(bytea,bytea,jsonb),
    admin_provision.accept_request(uuid,text,bytea,text,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.enrollment_requests(bytea),admin_signin.change_enrollment_request(bytea,bytea,jsonb)
    TO umnia_admin_signin;
GRANT EXECUTE ON FUNCTION admin_provision.accept_request(uuid,text,bytea,text,text) TO umnia_admin_enrollment;
