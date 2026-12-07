RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));

DO $install$ BEGIN
    IF to_regrole('umnia_admin_signin') IS NULL THEN
        CREATE ROLE umnia_admin_signin NOLOGIN;
        CREATE SCHEMA admin_signin AUTHORIZATION umnia_admin_migrator;
    ELSIF NOT EXISTS (SELECT FROM pg_namespace WHERE nspname='admin_signin'
        AND nspowner='umnia_admin_migrator'::regrole AND obj_description(oid,'pg_namespace')='umnia-admin-signin-v1')
    THEN RAISE EXCEPTION 'Unrecognized Admin sign-in role'; END IF;
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin'
        AND (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member='umnia_admin_signin'::regrole OR roleid='umnia_admin_signin'::regrole)
    THEN RAISE EXCEPTION 'Unexpected Admin sign-in role privileges'; END IF;
END $install$;
SET LOCAL ROLE umnia_admin_migrator;
SELECT obj_description('admin_signin'::regnamespace,'pg_namespace') IS NULL AS install_signin
\gset
COMMENT ON SCHEMA admin_signin IS 'umnia-admin-signin-v1';
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin_signin;
GRANT USAGE ON SCHEMA admin_signin TO umnia_admin_signin;

\if :install_signin
CREATE TABLE admin_signin.session_keys (
    session_digest bytea PRIMARY KEY REFERENCES admin_auth.sessions(session_digest) ON DELETE CASCADE,
    credential_id bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    csrf_digest bytea NOT NULL CHECK (octet_length(csrf_digest)=32 AND csrf_digest<>session_digest)
);
\endif

CREATE OR REPLACE FUNCTION admin_signin.require_login() RETURNS void
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF session_user<>'umnia_admin_signin' OR coalesce(SYSTEM_USER,'') NOT IN ('peer:umnia_admin_signin','scram-sha-256:umnia_admin_signin')
       OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname=session_user AND rolcanlogin
           AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT FROM pg_auth_members WHERE member=session_user::regrole OR roleid=session_user::regrole)
    THEN RAISE EXCEPTION 'Authenticated dedicated Admin sign-in login required' USING ERRCODE='42501'; END IF;
    IF current_setting('transaction_isolation')<>'read committed' THEN RAISE EXCEPTION 'Admin sign-in requires READ COMMITTED'; END IF;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.begin_login(challenge_digest bytea,browser_digest bytea,origin text)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    issued timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    IF $3 IS DISTINCT FROM 'https://rootumnia.localhost:8443' OR $1 IS NULL OR octet_length($1)<>32
       OR $2 IS NULL OR octet_length($2)<>32 OR $1=$2 THEN RETURN false; END IF;
    -- Serialize issuance across instances and bound expired/consumed login rows at source.
    PERFORM pg_advisory_xact_lock(hashtextextended('umnia_admin:login-options',0));
    issued := clock_timestamp();
    DELETE FROM admin_auth.challenges c WHERE c.purpose='login' AND c.expires_at<=issued;
    IF (SELECT count(*) FROM admin_auth.challenges c WHERE c.purpose='login' AND c.issued_at>issued-interval '1 minute')>=60
       OR (SELECT count(*) FROM admin_auth.challenges c WHERE c.purpose='login' AND c.browser_binding_digest=$2
           AND c.issued_at>issued-interval '1 minute')>=5 THEN RETURN false; END IF;
    INSERT INTO admin_auth.challenges(challenge_digest,browser_binding_digest,purpose,expected_origin,issued_at,expires_at)
        VALUES ($1,$2,'login',$3,issued,issued+interval '5 minutes') ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN false; END IF;
    UPDATE admin_auth.challenges c SET consumed_at=issued WHERE c.purpose='login' AND c.browser_binding_digest=$2
        AND c.challenge_digest<>$1 AND c.consumed_at IS NULL;
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.login_key(challenge_digest bytea,browser_digest bytea,origin text,credential_id bytea,user_handle bytea)
RETURNS TABLE(public_key_cose bytea,authorization_version bigint)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    RETURN QUERY SELECT c.public_key_cose,p.authorization_version FROM admin_auth.credentials c
        JOIN admin_auth.principals p ON p.id=c.principal_id
        WHERE c.credential_id=$4 AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL AND p.status='active' AND p.user_handle=$5
          AND EXISTS (SELECT FROM admin_auth.challenges ch WHERE ch.challenge_digest=$1 AND ch.browser_binding_digest=$2
              AND ch.purpose='login' AND ch.expected_origin=$3 AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp());
END $$;

CREATE OR REPLACE FUNCTION admin_signin.consume_challenge(challenge_digest bytea,browser_digest bytea,origin text)
RETURNS boolean LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    UPDATE admin_auth.challenges ch SET consumed_at=clock_timestamp() WHERE ch.challenge_digest=$1
        AND ch.browser_binding_digest=$2 AND ch.purpose='login' AND ch.expected_origin=$3
        AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp();
    RETURN FOUND;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.fail_login(challenge_digest bytea,browser_digest bytea,origin text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    IF admin_signin.consume_challenge($1,$2,$3) THEN
        INSERT INTO admin_auth.audit_events(operator_identity,action,outcome,correlation_id,reason)
            VALUES (session_user,'admin_signin','failure',gen_random_uuid(),'verification failed');
    END IF;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.finish_login(challenge_digest bytea,browser_digest bytea,origin text,
    credential_id bytea,user_handle bytea,expected_key bytea,expected_version bigint,new_count bigint,
    session_digest bytea,csrf_digest bytea,previous_session_digest bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    credential admin_auth.credentials%ROWTYPE;
    failure text;
    issued timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    -- Match the principal -> credential -> challenge -> session order of restore.
    SELECT p.id INTO principal FROM admin_auth.principals p WHERE p.user_handle=$5 AND p.status='active'
        AND p.authorization_version=$7 FOR UPDATE;
    SELECT c.* INTO credential FROM admin_auth.credentials c WHERE c.principal_id=principal AND c.credential_id=$4
        AND c.public_key_cose=$6 AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL FOR UPDATE;
    IF NOT admin_signin.consume_challenge($1,$2,$3) THEN RETURN false; END IF;
    IF credential.credential_id IS NULL OR $8 IS NULL OR $8 NOT BETWEEN 0 AND 4294967295
       OR $9 IS NULL OR octet_length($9)<>32 OR $10 IS NULL OR octet_length($10)<>32 OR $9 IN ($1,$2,$10)
       OR $10 IN ($1,$2) OR ($11 IS NOT NULL AND (octet_length($11)<>32 OR $11=$9)) THEN
        failure := 'verification failed';
    ELSIF NOT ((credential.sign_count=0 AND $8=0) OR $8>credential.sign_count) THEN
        failure := 'signature counter did not advance';
    ELSE
        issued := clock_timestamp();
        INSERT INTO admin_auth.sessions(session_digest,principal_id,authorization_version,issued_at,idle_expires_at,expires_at)
            VALUES ($9,principal,$7,issued,issued+interval '15 minutes',issued+interval '8 hours') ON CONFLICT DO NOTHING;
        IF NOT FOUND THEN failure := 'session rotation failed'; END IF;
    END IF;
    IF failure IS NOT NULL THEN
        INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id,reason)
            VALUES (session_user,principal,'admin_signin','failure',gen_random_uuid(),failure);
        RETURN false;
    END IF;
    INSERT INTO admin_signin.session_keys(session_digest,credential_id,csrf_digest) VALUES ($9,$4,$10);
    UPDATE admin_auth.credentials c SET sign_count=$8 WHERE c.credential_id=$4;
    UPDATE admin_auth.sessions s SET revoked_at=issued WHERE s.session_digest=$11 AND s.revoked_at IS NULL;
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (principal,principal,'admin_signin','success',gen_random_uuid());
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.lock_session(session_digest bytea) RETURNS uuid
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
    principal := admin_signin.lock_session($1);
    IF principal IS NULL THEN RETURN; END IF;
    checked := clock_timestamp();
    UPDATE admin_auth.sessions s SET idle_expires_at=least(s.expires_at,checked+interval '15 minutes')
        WHERE s.session_digest=$1 AND s.idle_expires_at>checked AND s.expires_at>checked RETURNING s.idle_expires_at INTO deadline;
    IF FOUND THEN RETURN QUERY SELECT p.id,p.display_label,p.platform_role,deadline FROM admin_auth.principals p WHERE p.id=principal; END IF;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.logout(session_digest bytea,csrf_digest bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_session($1);
    IF principal IS NULL THEN RETURN true; END IF;
    IF NOT EXISTS (SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2) THEN RETURN false; END IF;
    UPDATE admin_auth.sessions s SET revoked_at=clock_timestamp() WHERE s.session_digest=$1;
    INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id)
        VALUES (principal,principal,'admin_logout','success',gen_random_uuid());
    RETURN true;
END $$;

DO $privileges$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    tbl regclass := 'admin_signin.session_keys'::regclass;
    fn record;
BEGIN
    IF EXISTS (SELECT FROM pg_namespace n,LATERAL aclexplode(n.nspacl) a WHERE n.oid='admin_signin'::regnamespace
        AND a.grantee<>owner_id AND (a.grantee<>'umnia_admin_signin'::regrole OR a.privilege_type<>'USAGE' OR a.is_grantable))
       OR NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c,LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c,LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected sign-in schema or table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_signin.require_login()'::regprocedure,false),
        ('admin_signin.consume_challenge(bytea,bytea,text)'::regprocedure,false),
        ('admin_signin.lock_session(bytea)'::regprocedure,false),
        ('admin_signin.begin_login(bytea,bytea,text)'::regprocedure,true),
        ('admin_signin.login_key(bytea,bytea,text,bytea,bytea)'::regprocedure,true),
        ('admin_signin.finish_login(bytea,bytea,text,bytea,bytea,bytea,bigint,bigint,bytea,bytea,bytea)'::regprocedure,true),
        ('admin_signin.fail_login(bytea,bytea,text)'::regprocedure,true),
        ('admin_signin.whoami(bytea)'::regprocedure,true),
        ('admin_signin.logout(bytea,bytea)'::regprocedure,true)
    ) v(proc,callable) LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn.proc);
        IF fn.callable THEN EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO umnia_admin_signin',fn.proc); END IF;
        IF EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a WHERE p.oid=fn.proc
            AND (p.proowner<>owner_id OR (a.grantee<>owner_id AND (NOT fn.callable OR a.grantee<>'umnia_admin_signin'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected sign-in function owner or privileges'; END IF;
    END LOOP;
END $privileges$;
