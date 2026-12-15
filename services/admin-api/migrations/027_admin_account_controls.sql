RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- Temporary suspension is independent of the disabled/recovery state.
CREATE TABLE IF NOT EXISTS admin_signin.account_blocks (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id)
);
REVOKE ALL ON admin_signin.account_blocks FROM PUBLIC, umnia_admin_signin;

-- Both login profiles insert here after locking the principal. Returning NULL
-- uses the existing failed-session path without returning a valid cookie.
CREATE OR REPLACE FUNCTION admin_signin.check_account_block() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF EXISTS (SELECT FROM admin_signin.account_blocks WHERE principal_id=NEW.principal_id)
        THEN RETURN NULL; END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION admin_signin.check_account_block() FROM PUBLIC;
CREATE OR REPLACE TRIGGER check_account_block BEFORE INSERT ON admin_auth.sessions
    FOR EACH ROW EXECUTE FUNCTION admin_signin.check_account_block();

-- A physical recovery retires all credentials. Do not carry a temporary
-- suspension across a new operator-verified identity or strand a restored host.
CREATE OR REPLACE FUNCTION admin_signin.retire_account_block() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    DELETE FROM admin_signin.account_blocks WHERE principal_id=NEW.id;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION admin_signin.retire_account_block() FROM PUBLIC;
CREATE OR REPLACE TRIGGER retire_account_block AFTER UPDATE OF status ON admin_auth.principals
    FOR EACH ROW WHEN (NEW.status='disabled') EXECUTE FUNCTION admin_signin.retire_account_block();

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
            'blocked',EXISTS (SELECT FROM admin_signin.account_blocks b WHERE b.principal_id=p.id),
            'status', p.status, 'credentials', (SELECT count(*) FROM admin_auth.credentials c
                WHERE c.principal_id=p.id AND c.revoked_at IS NULL AND c.verified_at IS NOT NULL),
            'created_at', p.created_at) ORDER BY p.created_at) FROM admin_auth.principals p),
        'operators', (SELECT jsonb_agg(jsonb_build_object('login',r.rolname,'label',l.label,'enabled',r.rolcanlogin)
            ORDER BY r.rolname) FROM admin_signin.recovery_logins r
            LEFT JOIN admin_signin.recovery_labels l ON l.login=r.rolname AND l.role_id=r.oid));

END $$;

CREATE OR REPLACE FUNCTION admin_signin.change_account(digest bytea,proof bytea,data jsonb)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    actor uuid;
    target uuid;
    op text:=data->>'action';
    label text:=trim(data->>'label');
    subject admin_auth.principals%ROWTYPE;
BEGIN
    PERFORM admin_signin.require_login();
    IF op IS NULL OR op NOT IN ('rename','block','unblock')
        OR coalesce(data->>'id','') !~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
        THEN RETURN false; END IF;
    target:=(data->>'id')::uuid;
    -- Serialize reciprocal actions before either caller takes a shared row lock.
    PERFORM pg_advisory_xact_lock(hashtextextended('umnia_admin:account-management',0));
    actor:=admin_signin.lock_session($1);
    IF actor IS NULL OR actor=target OR NOT EXISTS (
        SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2
    ) THEN RETURN false; END IF;
    SELECT * INTO subject FROM admin_auth.principals WHERE id=target AND status='active' FOR UPDATE NOWAIT;
    IF NOT FOUND OR subject.authorization_version::text IS DISTINCT FROM data->>'version'
       OR subject.display_label IS DISTINCT FROM data->>'previous'
       OR admin_signin.lock_session($1) IS DISTINCT FROM actor THEN RETURN false; END IF;
    IF op='rename' THEN
        IF jsonb_typeof(data->'label') IS DISTINCT FROM 'string' OR length(label) NOT BETWEEN 1 AND 128
            OR label ~ '[[:cntrl:]]' OR label=subject.display_label THEN RETURN false; END IF;
        UPDATE admin_auth.principals SET display_label=label WHERE id=target;
    ELSE
        IF op='block' THEN
            INSERT INTO admin_signin.account_blocks VALUES(target) ON CONFLICT DO NOTHING;
        ELSE
            DELETE FROM admin_signin.account_blocks WHERE principal_id=target;
        END IF;
        IF NOT FOUND THEN RETURN false; END IF;
        UPDATE admin_auth.principals SET authorization_version=authorization_version+1 WHERE id=target;
        UPDATE admin_auth.sessions SET revoked_at=clock_timestamp() WHERE principal_id=target AND revoked_at IS NULL;
    END IF;
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES(actor,target,'admin_account_'||op,'success',gen_random_uuid());
    RETURN true;
EXCEPTION WHEN lock_not_available THEN RETURN false;
END $$;
REVOKE ALL ON FUNCTION admin_signin.change_account(bytea,bytea,jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.change_account(bytea,bytea,jsonb) TO umnia_admin_signin;

CREATE OR REPLACE FUNCTION admin_signin.console_audit(session_digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    IF admin_signin.lock_session($1) IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT coalesce(jsonb_agg(events),'[]'::jsonb) FROM (
        SELECT e.recorded_at,coalesce(p.display_label,e.operator_identity,'Sistem') AS actor,
            e.actor_principal_id,e.target_principal_id,e.action,e.outcome,e.correlation_id
        FROM admin_auth.audit_events e LEFT JOIN admin_auth.principals p ON p.id=e.actor_principal_id
        ORDER BY e.recorded_at DESC,e.id DESC LIMIT 100
    ) events);
END $$;
