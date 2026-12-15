RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- A deny list narrows existing recovery authority. It never grants a database role.
CREATE TABLE IF NOT EXISTS admin_signin.loss_approval_blocks (
    login text PRIMARY KEY,
    role_id oid UNIQUE NOT NULL
);
CREATE OR REPLACE VIEW admin_signin.loss_operators AS
    SELECT DISTINCT r.oid,r.rolname,r.rolcanlogin,
        (r.rolcanlogin AND r.rolconnlimit<>0
         AND has_database_privilege(r.oid,current_database(),'CONNECT')
         AND has_schema_privilege(r.oid,'admin_recovery','USAGE')
         AND has_function_privilege(r.oid,'admin_recovery.approve_password_key_loss(uuid,uuid)','EXECUTE')
         AND (r.rolvaliduntil IS NULL OR r.rolvaliduntil>clock_timestamp())
         AND NOT (r.rolsuper OR r.rolbypassrls OR r.rolreplication OR r.rolcreatedb OR r.rolcreaterole)
         AND NOT EXISTS (SELECT FROM pg_auth_members a WHERE a.member=r.oid AND
            (a.roleid<>to_regrole('umnia_admin_recovery') OR a.admin_option))
         AND NOT EXISTS (SELECT FROM pg_auth_members a WHERE a.roleid=r.oid)) AS eligible,
        EXISTS (SELECT FROM admin_signin.loss_approval_blocks b WHERE b.login=r.rolname OR b.role_id=r.oid) AS paused
    FROM pg_roles r JOIN admin_signin.recovery_logins l ON l.oid=r.oid;
REVOKE ALL ON admin_signin.loss_approval_blocks,admin_signin.loss_operators FROM PUBLIC,umnia_admin_signin,umnia_admin_recovery;

CREATE OR REPLACE FUNCTION admin_account_recovery.require_operator(issuer boolean) RETURNS void
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    expected_role oid := CASE WHEN issuer THEN 'umnia_admin_grant_issuer'::regrole ELSE 'umnia_admin_recovery'::regrole END;
    pattern text := CASE WHEN issuer THEN '^umnia_issue_[a-z0-9_]+$' ELSE '^umnia_recover_[a-z0-9_]+$' END;
    peer_name text := CASE WHEN issuer THEN 'root' ELSE session_user END;
BEGIN
    IF coalesce(SYSTEM_USER,'') NOT IN ('peer:'||peer_name,'scram-sha-256:'||session_user)
       OR current_setting('transaction_isolation')<>'read committed'
       OR NOT EXISTS (SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member=r.oid
            WHERE r.rolname=session_user AND r.rolname~pattern AND r.rolcanlogin
              AND NOT (r.rolsuper OR r.rolbypassrls OR r.rolreplication OR r.rolcreatedb OR r.rolcreaterole)
              AND m.roleid=expected_role AND NOT m.admin_option
              AND NOT EXISTS (SELECT FROM pg_auth_members a WHERE a.member=r.oid AND a.roleid<>m.roleid)
              AND NOT EXISTS (SELECT FROM pg_auth_members a WHERE a.roleid=r.oid))
    THEN RAISE EXCEPTION 'Dedicated account recovery operator required' USING ERRCODE='42501'; END IF;
    IF NOT issuer THEN
        PERFORM pg_advisory_xact_lock_shared(hashtextextended('umnia_admin:loss-approval',0));
        IF EXISTS (SELECT FROM admin_signin.loss_approval_blocks b
            WHERE b.login=session_user OR b.role_id=session_user::regrole::oid)
        THEN RAISE EXCEPTION 'Account recovery approval paused' USING ERRCODE='42501'; END IF;
    END IF;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.set_loss_permission(digest bytea,proof bytea,data jsonb)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    actor uuid;
    operator_row admin_signin.loss_operators%ROWTYPE;
    pause boolean;
BEGIN
    PERFORM admin_signin.require_login();
    IF jsonb_typeof(data->'paused') IS DISTINCT FROM 'boolean' THEN RETURN false; END IF;
    pause:=(data->>'paused')::boolean;
    PERFORM pg_advisory_xact_lock(hashtextextended('umnia_admin:loss-approval',0));
    actor:=admin_signin.lock_session($1);
    IF actor IS NULL OR NOT EXISTS (
        SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2
    ) THEN RETURN false; END IF;
    SELECT * INTO operator_row FROM admin_signin.loss_operators r
        WHERE r.rolname::text=data->>'login' AND r.oid::text=data->>'role_id' AND r.eligible;
    IF NOT FOUND OR operator_row.paused=pause THEN RETURN false; END IF;
    IF pause THEN
        IF NOT EXISTS (SELECT FROM admin_signin.loss_operators r
            WHERE r.oid<>operator_row.oid AND r.eligible AND NOT r.paused) THEN RETURN false; END IF;
        INSERT INTO admin_signin.loss_approval_blocks VALUES(operator_row.rolname,operator_row.oid);
    ELSE
        -- After role replacement or rename, require host-side reconciliation.
        DELETE FROM admin_signin.loss_approval_blocks b
            WHERE b.login=operator_row.rolname AND b.role_id=operator_row.oid;
        IF NOT FOUND THEN RETURN false; END IF;
    END IF;
    INSERT INTO admin_auth.audit_events(actor_principal_id,action,outcome,correlation_id,reason)
        VALUES(actor,CASE WHEN pause THEN 'loss_approval_paused' ELSE 'loss_approval_resumed' END,
            'success',gen_random_uuid(),operator_row.rolname);
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_signin.set_loss_permission(bytea,bytea,jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.set_loss_permission(bytea,bytea,jsonb) TO umnia_admin_signin;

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
        'operators', (SELECT jsonb_agg(jsonb_build_object('login',r.rolname,'label',l.label,'enabled',r.rolcanlogin,
            'role_id',r.oid::text,'eligible',r.eligible,'paused',r.paused,'can_pause',r.eligible AND NOT r.paused
            AND EXISTS (SELECT FROM admin_signin.loss_operators alt WHERE alt.eligible AND NOT alt.paused AND alt.oid<>r.oid))
            ORDER BY r.rolname) FROM admin_signin.loss_operators r
            LEFT JOIN admin_signin.recovery_labels l ON l.login=r.rolname AND l.role_id=r.oid));

END $$;

CREATE OR REPLACE FUNCTION admin_signin.console_audit(session_digest bytea)
RETURNS jsonb LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    IF admin_signin.lock_session($1) IS NULL THEN RETURN NULL; END IF;
    RETURN (SELECT coalesce(jsonb_agg(events),'[]'::jsonb) FROM (
        SELECT e.recorded_at,coalesce(p.display_label,e.operator_identity,'Sistem') AS actor,
            CASE WHEN e.action IN ('loss_approval_paused','loss_approval_resumed') THEN e.reason END AS operator_login,
            e.actor_principal_id,e.target_principal_id,e.action,e.outcome,e.correlation_id
        FROM admin_auth.audit_events e LEFT JOIN admin_auth.principals p ON p.id=e.actor_principal_id
        ORDER BY e.recorded_at DESC,e.id DESC LIMIT 100
    ) events);
END $$;
