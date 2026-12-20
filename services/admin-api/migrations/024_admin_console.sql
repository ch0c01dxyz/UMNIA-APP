RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

CREATE TABLE IF NOT EXISTS admin_signin.console_settings (
    setting_key text PRIMARY KEY CHECK (setting_key IN ('ai_router')),
    setting_value jsonb NOT NULL CHECK (jsonb_typeof(setting_value) = 'object'),
    updated_by uuid NOT NULL REFERENCES admin_auth.principals(id),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Directory metadata never confers database membership or approval authority.
CREATE TABLE IF NOT EXISTS admin_signin.recovery_labels (
    login text PRIMARY KEY,
    role_id oid NOT NULL,
    label text NOT NULL CHECK (length(label) BETWEEN 1 AND 64)
);
CREATE OR REPLACE VIEW admin_signin.recovery_logins AS
    SELECT r.oid, r.rolname, r.rolcanlogin FROM pg_roles r
    JOIN pg_auth_members m ON m.member=r.oid AND m.roleid=to_regrole('umnia_admin_recovery')
    WHERE r.rolname ~ '^umnia_recover_[a-z0-9_]+$';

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
            'status', p.status, 'credentials', (SELECT count(*) FROM admin_auth.credentials c
                WHERE c.principal_id=p.id AND c.revoked_at IS NULL AND c.verified_at IS NOT NULL),
            'created_at', p.created_at) ORDER BY p.created_at) FROM admin_auth.principals p),
        'operators', (SELECT jsonb_agg(jsonb_build_object('login',r.rolname,'label',l.label,'enabled',r.rolcanlogin)
            ORDER BY r.rolname) FROM admin_signin.recovery_logins r
            LEFT JOIN admin_signin.recovery_labels l ON l.login=r.rolname AND l.role_id=r.oid));

END $$;

CREATE OR REPLACE FUNCTION admin_signin.set_console_setting(session_digest bytea, csrf_digest bytea, setting_key text, setting_value jsonb)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE principal uuid;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_session($1);
    IF principal IS NULL OR NOT EXISTS (
        SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2
    ) OR jsonb_typeof($4) IS DISTINCT FROM 'object' THEN RETURN false; END IF;
    IF $3='operator_label' THEN
        IF jsonb_typeof($4->'label') IS DISTINCT FROM 'string' OR length($4->>'label')>64
            OR ($4->>'label') ~ '[[:cntrl:]]' OR NOT EXISTS (
                SELECT FROM admin_signin.recovery_logins WHERE rolname::text=$4->>'login'
            ) THEN RETURN false; END IF;
        IF trim($4->>'label')='' THEN
            DELETE FROM admin_signin.recovery_labels WHERE login=$4->>'login';
        ELSE
            INSERT INTO admin_signin.recovery_labels(login,role_id,label)
                SELECT rolname,oid,trim($4->>'label') FROM admin_signin.recovery_logins WHERE rolname::text=$4->>'login'
            ON CONFLICT (login) DO UPDATE SET label=EXCLUDED.label, role_id=EXCLUDED.role_id;
        END IF;
    ELSIF $3='ai_router' THEN
        IF ($4->>'base_url') NOT IN ('http://localhost:20127/v1','http://localhost:20128/v1')
            OR coalesce($4->>'model','') !~ '^[A-Za-z0-9]([A-Za-z0-9._/-]{0,159}|[A-Za-z0-9._/-]{0,154}:free)$'
            OR jsonb_typeof($4->'enabled') IS DISTINCT FROM 'boolean'
            OR $4 IS DISTINCT FROM jsonb_build_object('enabled',$4->'enabled','model',$4->>'model','base_url',$4->>'base_url')
            OR $4->>'base_url' IS NULL THEN RETURN false; END IF;
        INSERT INTO admin_signin.console_settings(setting_key, setting_value, updated_by)
            VALUES ($3,$4,principal)
        ON CONFLICT ON CONSTRAINT console_settings_pkey DO UPDATE
            SET setting_value=EXCLUDED.setting_value,updated_by=EXCLUDED.updated_by,updated_at=now();
    ELSE RETURN false;
    END IF;
    INSERT INTO admin_auth.audit_events(actor_principal_id,action,outcome,correlation_id,reason)
        VALUES (principal,'console_setting_changed','success',gen_random_uuid(),
            CASE WHEN $3='operator_label' THEN 'operator_label: '||($4->>'login') ELSE $3 END);
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.console_audit(session_digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    IF admin_signin.lock_session($1) IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT coalesce(jsonb_agg(events),'[]'::jsonb) FROM (
        SELECT e.recorded_at,coalesce(p.display_label,e.operator_identity,'Sistem') AS actor,
            e.action,e.outcome,e.correlation_id
        FROM admin_auth.audit_events e LEFT JOIN admin_auth.principals p ON p.id=e.actor_principal_id
        ORDER BY e.recorded_at DESC,e.id DESC LIMIT 100
    ) events);
END $$;

REVOKE ALL ON admin_signin.console_settings, admin_signin.recovery_labels, admin_signin.recovery_logins FROM PUBLIC, umnia_admin_signin;
REVOKE ALL ON FUNCTION admin_signin.console_settings(bytea), admin_signin.set_console_setting(bytea,bytea,text,jsonb),
    admin_signin.console_audit(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.console_settings(bytea), admin_signin.set_console_setting(bytea,bytea,text,jsonb),
    admin_signin.console_audit(bytea) TO umnia_admin_signin;
