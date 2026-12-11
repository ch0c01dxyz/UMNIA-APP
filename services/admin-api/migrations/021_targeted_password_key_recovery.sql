RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema',0));
DO $$ BEGIN
    IF to_regrole('umnia_admin_account_redeemer') IS NULL THEN
        CREATE ROLE umnia_admin_account_redeemer NOLOGIN;
        CREATE SCHEMA admin_account_recovery AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='admin_account_recovery'
        AND nspowner='umnia_admin_migrator'::regrole AND obj_description(oid,'pg_namespace')='umnia-targeted-recovery-v1')
    THEN RAISE EXCEPTION 'Unrecognized account recovery installation'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_account_redeemer' AND
            (rolsuper OR rolbypassrls OR rolreplication OR rolcreatedb OR rolcreaterole))
       OR EXISTS (SELECT FROM pg_auth_members WHERE 'umnia_admin_account_redeemer'::regrole IN (member,roleid))
    THEN RAISE EXCEPTION 'Unexpected account recovery role privileges'; END IF;
END $$;
SET LOCAL ROLE umnia_admin_migrator;
COMMENT ON SCHEMA admin_account_recovery IS 'umnia-targeted-recovery-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_account_redeemer;
GRANT USAGE ON SCHEMA admin_account_recovery TO umnia_admin_account_redeemer;
SELECT to_regclass('admin_account_recovery.cases') IS NULL AS install_account_cases
\gset
\if :install_account_cases
CREATE TABLE admin_account_recovery.cases (
    case_id uuid PRIMARY KEY,
    principal_id uuid NOT NULL REFERENCES admin_signin.password_profiles(principal_id),
    authorization_version bigint NOT NULL,
    approval_deadline timestamptz,
    grant_digest bytea UNIQUE REFERENCES admin_auth.enrollment_grants(grant_digest),
    UNIQUE (principal_id,authorization_version)
);
\endif

CREATE OR REPLACE FUNCTION admin_account_recovery.require_browser() RETURNS void
LANGUAGE plpgsql SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    IF session_user<>'umnia_admin_account_redeemer' OR coalesce(SYSTEM_USER,'') NOT IN
       ('peer:umnia_admin_signin','scram-sha-256:umnia_admin_account_redeemer')
       OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname=session_user AND rolcanlogin AND
            NOT (rolsuper OR rolbypassrls OR rolreplication OR rolcreatedb OR rolcreaterole))
       OR EXISTS (SELECT FROM pg_auth_members WHERE session_user::regrole IN (member,roleid))
       OR current_setting('transaction_isolation')<>'read committed'
    THEN RAISE EXCEPTION 'Dedicated account recovery browser required' USING ERRCODE='42501'; END IF;
END $$;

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
END $$;

CREATE OR REPLACE FUNCTION admin_recovery.approve_password_key_loss(case_id uuid,principal uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    staff admin_auth.principals%ROWTYPE;
    issued timestamptz;
BEGIN
    PERFORM admin_account_recovery.require_operator(false);
    SELECT p.* INTO staff FROM admin_auth.principals p WHERE p.id=$2 FOR UPDATE;
    IF $1 IS NULL OR NOT FOUND THEN RAISE EXCEPTION 'Account recovery unavailable'; END IF;
    issued := clock_timestamp();
    IF staff.status='active' AND EXISTS (SELECT FROM admin_signin.password_profiles f JOIN admin_auth.credentials c
        ON c.principal_id=f.principal_id AND c.credential_id=f.credential_id WHERE f.principal_id=$2
        AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL AND f.password_hash IS NOT NULL)
    THEN
        UPDATE admin_auth.principals SET status='disabled',authorization_version=authorization_version+1 WHERE id=$2;
        INSERT INTO admin_account_recovery.cases(case_id,principal_id,authorization_version,approval_deadline)
            VALUES ($1,$2,staff.authorization_version+1,issued+interval '10 minutes');
    ELSE
        UPDATE admin_account_recovery.cases c SET approval_deadline=issued+interval '10 minutes',grant_digest=NULL
            WHERE staff.status='disabled' AND c.case_id=$1 AND c.principal_id=$2 AND c.authorization_version=staff.authorization_version;
        IF NOT FOUND THEN RAISE EXCEPTION 'Account recovery unavailable'; END IF;
    END IF;
    UPDATE admin_auth.credentials c SET revoked_at=issued WHERE c.principal_id=$2 AND c.revoked_at IS NULL;
    UPDATE admin_auth.enrollment_grants g SET revoked_at=issued WHERE g.principal_id=$2 AND g.revoked_at IS NULL;
    UPDATE admin_auth.challenges ch SET consumed_at=issued WHERE ch.consumed_at IS NULL AND (ch.principal_id=$2 OR EXISTS
        (SELECT FROM admin_signin.password_challenges b WHERE b.principal_id=$2 AND b.challenge_digest=ch.challenge_digest));
    UPDATE admin_auth.sessions s SET revoked_at=issued WHERE s.principal_id=$2 AND s.revoked_at IS NULL;
    DELETE FROM admin_issuance.approvals a WHERE a.principal_id=$2;
    DELETE FROM admin_redemption.bindings b WHERE b.principal_id=$2;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES(session_user,$2,'password_key_loss_approved','success',$1);
END $$;

CREATE OR REPLACE FUNCTION admin_recovery.issue_password_key_loss(case_id uuid,principal uuid,digest bytea) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    ver bigint;
    issued timestamptz;
BEGIN
    PERFORM admin_account_recovery.require_operator(true);
    SELECT p.authorization_version INTO ver FROM admin_auth.principals p WHERE p.id=$2 AND p.status='disabled' FOR UPDATE;
    issued := clock_timestamp();
    IF NOT FOUND OR $3 IS NULL OR octet_length($3)<>32 THEN RAISE EXCEPTION 'Account recovery unavailable'; END IF;
    UPDATE admin_account_recovery.cases c SET approval_deadline=NULL WHERE c.case_id=$1 AND c.principal_id=$2
        AND c.authorization_version=ver AND c.approval_deadline>issued AND c.grant_digest IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION 'Fresh account recovery approval required'; END IF;
    INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,issued_at,expires_at)
        VALUES ($3,$2,'enroll',issued,issued+interval '10 minutes');
    UPDATE admin_account_recovery.cases c SET grant_digest=$3 WHERE c.case_id=$1;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES(session_user,$2,'password_key_loss_grant_issued','success',$1);
END $$;

CREATE OR REPLACE FUNCTION admin_account_recovery.redeem(grant_digest bytea,session_digest bytea) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    staff uuid;
    redeemed timestamptz;
    recovery_case uuid;
BEGIN
    PERFORM admin_account_recovery.require_browser();
    IF $2 IS NULL OR octet_length($2)<>32 OR $1=$2 THEN RETURN NULL; END IF;
    SELECT p.id INTO staff FROM admin_auth.principals p JOIN admin_account_recovery.cases c ON c.principal_id=p.id
        WHERE c.grant_digest=$1 FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN NULL; END IF;
    redeemed := clock_timestamp();
    INSERT INTO admin_initial.redemptions(grant_digest,principal_id,authorization_version,session_digest,expires_at)
        SELECT $1,p.id,p.authorization_version,$2,redeemed+interval '10 minutes'
        FROM admin_account_recovery.cases c JOIN admin_auth.principals p
            ON p.id=c.principal_id AND p.authorization_version=c.authorization_version
        JOIN admin_auth.enrollment_grants g ON g.grant_digest=c.grant_digest AND g.principal_id=p.id
        WHERE p.id=staff AND c.grant_digest=$1 AND p.status='disabled' AND g.purpose='enroll'
            AND g.consumed_at IS NULL AND g.revoked_at IS NULL AND g.issued_at<=redeemed AND g.expires_at>redeemed
        ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN NULL; END IF;
    UPDATE admin_auth.enrollment_grants SET consumed_at=redeemed WHERE admin_auth.enrollment_grants.grant_digest=$1;
    SELECT c.case_id INTO STRICT recovery_case FROM admin_account_recovery.cases c WHERE c.grant_digest=$1;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES(session_user,staff,'password_key_loss_grant_redeemed','success',recovery_case);
    RETURN staff;
END $$;

CREATE OR REPLACE FUNCTION admin_account_recovery.principal(session_digest bytea) RETURNS uuid
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
BEGIN
    PERFORM admin_account_recovery.require_browser();
    RETURN (SELECT p.id FROM admin_initial.redemptions r JOIN admin_account_recovery.cases c
            ON c.grant_digest=r.grant_digest AND c.principal_id=r.principal_id AND c.authorization_version=r.authorization_version
        JOIN admin_auth.principals p ON p.id=c.principal_id AND p.authorization_version=c.authorization_version
        JOIN admin_auth.enrollment_grants g ON g.grant_digest=c.grant_digest AND g.principal_id=p.id
        WHERE r.session_digest=$1 AND p.status='disabled' AND r.expires_at>clock_timestamp() AND g.purpose='enroll'
          AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL);
END $$;

-- All browser key staging functions reach this owner-only dispatch through lock_principal
-- or directly for proof lookup. Each session_user is confined to its own receipt class.

CREATE OR REPLACE FUNCTION admin_initial.enrollment_principal(session_digest bytea)
RETURNS uuid LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF session_user='umnia_admin_account_redeemer' THEN RETURN admin_account_recovery.principal($1); END IF;
    PERFORM admin_initial.require_redeemer();
    RETURN (SELECT r.principal_id FROM admin_initial.redemptions r
        JOIN admin_auth.enrollment_grants g ON g.grant_digest=r.grant_digest AND g.principal_id=r.principal_id
        JOIN admin_auth.principals p ON p.id=r.principal_id AND p.authorization_version=r.authorization_version
        WHERE r.session_digest=$1 AND r.expires_at>clock_timestamp() AND g.purpose='enroll'
          AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL AND admin_initial.eligible(p.id));
END $$;
-- A previous global restore case must never authorize this distinct suspension.
CREATE OR REPLACE FUNCTION admin_issuance.check_request(case_id uuid, principal uuid, role_name regrole, login_prefix text)
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid
        WHERE r.rolname = session_user AND r.rolname ~ ('^' || login_prefix || '[a-z0-9_]+$')
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
          AND m.roleid = role_name AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.member = r.oid AND x.roleid <> m.roleid)
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.roleid = r.oid)
    ) THEN RAISE EXCEPTION 'Dedicated operator login required' USING ERRCODE = '42501'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Recovery requires READ COMMITTED isolation';
    END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id = principal AND p.status = 'disabled' FOR UPDATE;
    IF NOT FOUND OR EXISTS (SELECT FROM admin_account_recovery.cases a JOIN admin_auth.principals p
        ON p.id=a.principal_id AND p.authorization_version=a.authorization_version WHERE p.id=$2)
       OR NOT EXISTS (SELECT FROM admin_issuance.current_restore c WHERE c.case_id = $1)
    THEN RAISE EXCEPTION 'No current restore for this disabled principal'; END IF;
END $$;
CREATE OR REPLACE FUNCTION admin_account_recovery.begin_registration(session_digest bytea,challenge_digest bytea) RETURNS bytea
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT admin_account_recovery.require_browser();
    SELECT user_handle FROM admin_initial.begin_registration($1,$2)
$$;

CREATE OR REPLACE FUNCTION admin_account_recovery.finish_registration(session_digest bytea,challenge_digest bytea,credential_id bytea,public_key_cose bytea,sign_count bigint) RETURNS boolean
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT admin_account_recovery.require_browser();
    SELECT admin_initial.finish_registration($1,$2,$3,$4,$5)
$$;

CREATE OR REPLACE FUNCTION admin_account_recovery.begin_proof(session_digest bytea,challenge_digest bytea) RETURNS bytea
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT admin_account_recovery.require_browser();
    SELECT admin_initial.begin_proof($1,$2)
$$;

CREATE OR REPLACE FUNCTION admin_account_recovery.proof_key(session_digest bytea,challenge_digest bytea,credential_id bytea) RETURNS TABLE(public_key_cose bytea,user_handle bytea)
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT admin_account_recovery.require_browser();
    SELECT * FROM admin_initial.proof_key($1,$2,$3)
$$;

CREATE OR REPLACE FUNCTION admin_account_recovery.finish_proof(session_digest bytea,challenge_digest bytea,credential_id bytea,new_count bigint) RETURNS boolean
LANGUAGE sql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
    SELECT admin_account_recovery.require_browser();
    SELECT admin_initial.finish_proof($1,$2,$3,$4)
$$;


CREATE OR REPLACE FUNCTION admin_account_recovery.activate(session_digest bytea,password_hash text) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,pg_temp AS $$
DECLARE
    staff uuid := admin_account_recovery.principal($1);
    recovery_case uuid;
BEGIN
    IF staff IS NULL THEN RETURN false; END IF;
    SELECT c.case_id INTO recovery_case FROM admin_account_recovery.cases c JOIN admin_initial.redemptions r
        ON r.grant_digest=c.grant_digest WHERE r.session_digest=$1 AND c.principal_id=staff;
    IF recovery_case IS NULL OR NOT admin_initial.activate_password_key($1,$2) THEN RETURN false; END IF;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES(session_user,staff,'password_key_loss_completed','success',recovery_case);
    RETURN true;
END $$;

DO $access$
DECLARE
    fn record;
    own oid := 'umnia_admin_migrator'::regrole;
BEGIN
    IF EXISTS (SELECT FROM pg_class c WHERE c.oid='admin_account_recovery.cases'::regclass AND
        (c.relkind<>'r' OR c.relowner<>own OR EXISTS (SELECT FROM aclexplode(c.relacl) a WHERE a.grantee<>own)
        OR EXISTS (SELECT FROM pg_attribute att,LATERAL aclexplode(att.attacl) a WHERE att.attrelid=c.oid AND a.grantee<>own)))
       OR EXISTS (SELECT FROM pg_namespace n,LATERAL aclexplode(n.nspacl) a WHERE n.oid='admin_account_recovery'::regnamespace
            AND a.grantee<>own AND (a.grantee<>'umnia_admin_account_redeemer'::regrole OR a.privilege_type<>'USAGE' OR a.is_grantable))
    THEN RAISE EXCEPTION 'Unexpected account recovery storage or schema privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_account_recovery.begin_registration(bytea,bytea)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.finish_registration(bytea,bytea,bytea,bytea,bigint)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.begin_proof(bytea,bytea)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.proof_key(bytea,bytea,bytea)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.finish_proof(bytea,bytea,bytea,bigint)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.principal(bytea)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.redeem(bytea,bytea)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_account_recovery.activate(bytea,text)'::regprocedure,'umnia_admin_account_redeemer'::regrole),
        ('admin_recovery.approve_password_key_loss(uuid,uuid)'::regprocedure,'umnia_admin_recovery'::regrole),
        ('admin_recovery.issue_password_key_loss(uuid,uuid,bytea)'::regprocedure,'umnia_admin_grant_issuer'::regrole),
        ('admin_account_recovery.require_operator(boolean)'::regprocedure,NULL::regrole),
        ('admin_account_recovery.require_browser()'::regprocedure,NULL::regrole)
    ) v(proc,login) LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn.proc);
        IF fn.login IS NOT NULL THEN EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO %s',fn.proc,fn.login); END IF;
        IF EXISTS (SELECT FROM pg_proc p WHERE p.oid=fn.proc AND (p.proowner<>own OR EXISTS (
            SELECT FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE a.grantee<>own AND (a.grantee IS DISTINCT FROM fn.login OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected account recovery function privileges'; END IF;
    END LOOP;
END $access$;
