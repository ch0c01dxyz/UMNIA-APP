RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regclass('admin_signin.password_profiles') IS NULL AS install_password_profiles
\gset
\if :install_password_profiles
CREATE TABLE admin_signin.password_profiles (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id),
    account_name text COLLATE "C" UNIQUE NOT NULL CHECK (account_name ~ '^[a-z][a-z0-9._-]{2,63}$'),
    password_hash text CHECK (password_hash COLLATE "C" ~ '^\$argon2id\$v=19\$m=19456,t=2,p=1\$[A-Za-z0-9+/]{22}\$[A-Za-z0-9+/]{43}$'),
    credential_id bytea UNIQUE REFERENCES admin_auth.credentials(credential_id),
    CHECK ((password_hash IS NULL)=(credential_id IS NULL))
);
CREATE TABLE admin_signin.password_challenges (
    challenge_digest bytea PRIMARY KEY REFERENCES admin_auth.challenges(challenge_digest) ON DELETE CASCADE,
    principal_id uuid NOT NULL REFERENCES admin_signin.password_profiles(principal_id),
    authorization_version bigint NOT NULL,
    credential_id bytea NOT NULL REFERENCES admin_auth.credentials(credential_id)
);
\endif

CREATE OR REPLACE FUNCTION admin_provision.register_pending_u2f(target uuid,label text,handle bytea,case_reason text,login text)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    -- Serialize the decision to create the principal with both enrollment entry points.
    LOCK TABLE admin_auth.principals IN SHARE ROW EXCLUSIVE MODE;
    IF EXISTS (SELECT FROM admin_auth.principals WHERE id=$1)
       AND NOT EXISTS (SELECT FROM admin_signin.password_profiles WHERE principal_id=$1 AND account_name=$5)
    THEN RAISE EXCEPTION 'Initial enrollment unavailable for this principal'; END IF;
    PERFORM admin_provision.register_pending($1,$2,$3,$4);
    INSERT INTO admin_signin.password_profiles(principal_id,account_name) VALUES ($1,$5)
        ON CONFLICT (principal_id) DO NOTHING;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.clear_password_profile() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    UPDATE admin_signin.password_profiles SET password_hash=NULL,credential_id=NULL WHERE principal_id=NEW.id;
    RETURN NULL;
END $$;
\if :install_password_profiles
CREATE TRIGGER retire_password_key AFTER UPDATE OF status ON admin_auth.principals
    FOR EACH ROW WHEN (NEW.status='disabled') EXECUTE FUNCTION admin_signin.clear_password_profile();
\endif

CREATE OR REPLACE FUNCTION admin_signin.password_key_options(account_name text,challenge_digest bytea,browser_digest bytea,origin text)
RETURNS TABLE(password_hash text,credential_id bytea)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    -- begin_login enforces the origin, shared issuance budget and binding rotation.
    IF NOT admin_signin.begin_login($2,$3,$4) THEN RETURN; END IF;
    RETURN QUERY WITH eligible AS (
        SELECT f.principal_id,p.authorization_version,f.password_hash,f.credential_id
        FROM admin_signin.password_profiles f JOIN admin_auth.principals p ON p.id=f.principal_id
        JOIN admin_auth.credentials c ON c.principal_id=f.principal_id AND c.credential_id=f.credential_id
        WHERE f.account_name=$1 AND p.status='active' AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL
          AND (SELECT count(*) FROM admin_signin.password_challenges b JOIN admin_auth.challenges ch USING (challenge_digest)
               WHERE b.principal_id=p.id AND ch.issued_at>clock_timestamp()-interval '1 minute')<5
    ), bound AS (
        INSERT INTO admin_signin.password_challenges(challenge_digest,principal_id,authorization_version,credential_id)
        SELECT $2,e.principal_id,e.authorization_version,e.credential_id FROM eligible e RETURNING principal_id
    ) SELECT e.password_hash,e.credential_id FROM eligible e JOIN bound b USING (principal_id);
END $$;

CREATE OR REPLACE FUNCTION admin_signin.password_key_lookup(challenge_digest bytea,browser_digest bytea,origin text,credential_id bytea)
RETURNS TABLE(public_key_cose bytea,user_handle bytea,authorization_version bigint)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    RETURN QUERY SELECT c.public_key_cose,p.user_handle,p.authorization_version
        FROM admin_signin.password_challenges b JOIN admin_auth.challenges ch USING (challenge_digest)
        JOIN admin_signin.password_profiles f ON f.principal_id=b.principal_id AND f.credential_id=b.credential_id
        JOIN admin_auth.principals p ON p.id=f.principal_id AND p.authorization_version=b.authorization_version
        JOIN admin_auth.credentials c ON c.principal_id=p.id AND c.credential_id=f.credential_id
        WHERE b.challenge_digest=$1 AND ch.browser_binding_digest=$2 AND ch.expected_origin=$3 AND c.credential_id=$4
          AND ch.purpose='login' AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp() AND p.status='active'
          AND c.revoked_at IS NULL AND c.verified_at IS NOT NULL;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.is_password_key_session(session_digest bytea) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    RETURN EXISTS (SELECT FROM admin_signin.password_profiles WHERE principal_id=admin_signin.lock_session($1));
END $$;

CREATE OR REPLACE FUNCTION admin_signin.login_key(challenge_digest bytea,browser_digest bytea,origin text,credential_id bytea,user_handle bytea)
RETURNS TABLE(public_key_cose bytea,authorization_version bigint)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_signin.require_login();
    RETURN QUERY SELECT c.public_key_cose,p.authorization_version FROM admin_auth.credentials c
        JOIN admin_auth.principals p ON p.id=c.principal_id
        WHERE c.credential_id=$4 AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL AND p.status='active' AND p.user_handle=$5
          AND NOT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=p.id)
          AND NOT EXISTS (SELECT FROM admin_signin.password_challenges b WHERE b.challenge_digest=$1)
          AND EXISTS (SELECT FROM admin_auth.challenges ch WHERE ch.challenge_digest=$1 AND ch.browser_binding_digest=$2
              AND ch.purpose='login' AND ch.expected_origin=$3 AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp());
END $$;

CREATE OR REPLACE FUNCTION admin_signin.lock_key_loss_session(session_digest bytea,csrf_digest bytea)
RETURNS uuid LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    -- Take the final write locks before using the normal session checker. Two
    -- callers must never upgrade shared principal/credential locks against each other.
    SELECT p.id INTO principal FROM admin_auth.principals p JOIN admin_auth.sessions s ON s.principal_id=p.id
        JOIN admin_signin.session_keys k ON k.session_digest=s.session_digest
        WHERE s.session_digest=$1 AND k.csrf_digest=$2 AND s.revoked_at IS NULL AND p.status='active'
          AND NOT EXISTS (SELECT FROM admin_signin.password_profiles f WHERE f.principal_id=p.id)
          AND p.authorization_version=s.authorization_version AND s.idle_expires_at>clock_timestamp()
          AND s.expires_at>clock_timestamp() FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM admin_auth.credentials c WHERE c.principal_id=principal ORDER BY c.credential_id FOR UPDATE;
    IF admin_signin.lock_session($1) IS DISTINCT FROM principal THEN RETURN NULL; END IF;
    PERFORM FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2 FOR SHARE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN principal;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.finish_verified_login(challenge_digest bytea,browser_digest bytea,origin text,
    credential_id bytea,user_handle bytea,expected_key bytea,expected_version bigint,new_count bigint,
    session_digest bytea,csrf_digest bytea,previous_session_digest bytea,password_key boolean)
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
    -- Keep the credential, version and ceremony binding under the principal lock.
    IF password_key THEN
        IF NOT EXISTS (SELECT FROM admin_signin.password_key_lookup($1,$2,$3,$4) k
            WHERE k.public_key_cose=$6 AND k.user_handle=$5 AND k.authorization_version=$7)
        THEN RETURN false; END IF;
    ELSIF EXISTS (SELECT FROM admin_signin.password_profiles WHERE principal_id=principal)
       OR EXISTS (SELECT FROM admin_signin.password_challenges b WHERE b.challenge_digest=$1) THEN
        RETURN false;
    END IF;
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

CREATE OR REPLACE FUNCTION admin_signin.finish_login(challenge_digest bytea,browser_digest bytea,origin text,
    credential_id bytea,user_handle bytea,expected_key bytea,expected_version bigint,new_count bigint,
    session_digest bytea,csrf_digest bytea,previous_session_digest bytea)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT admin_signin.finish_verified_login($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,false)
$$;

CREATE OR REPLACE FUNCTION admin_signin.finish_password_key(challenge_digest bytea,browser_digest bytea,origin text,
    credential_id bytea,user_handle bytea,expected_key bytea,expected_version bigint,new_count bigint,
    session_digest bytea,csrf_digest bytea,previous_session_digest bytea)
RETURNS boolean LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    SELECT admin_signin.finish_verified_login($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true)
$$;



DO $access$
DECLARE
    f record;
    own oid := 'umnia_admin_migrator'::regrole;
BEGIN
    IF EXISTS (SELECT FROM (VALUES ('admin_signin.password_profiles'::regclass),('admin_signin.password_challenges'::regclass)) v(tbl)
        JOIN pg_class c ON c.oid=v.tbl WHERE c.relowner<>own OR c.relkind<>'r'
          OR EXISTS (SELECT FROM aclexplode(c.relacl) a WHERE a.grantee<>own)
          OR EXISTS (SELECT FROM pg_attribute att,LATERAL aclexplode(att.attacl) a WHERE att.attrelid=c.oid AND a.grantee<>own))
       OR NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='admin_auth.principals'::regclass AND tgname='retire_password_key'
            AND tgfoid='admin_signin.clear_password_profile()'::regprocedure AND tgenabled IN ('O','A'))
    THEN RAISE EXCEPTION 'Unexpected password profile storage or trigger privileges'; END IF;
    FOR f IN SELECT * FROM (VALUES
        ('admin_provision.register_pending_u2f(uuid,text,bytea,text,text)'::regprocedure,'umnia_admin_enrollment'::regrole),
        ('admin_signin.password_key_options(text,bytea,bytea,text)'::regprocedure,'umnia_admin_signin'::regrole),
        ('admin_signin.password_key_lookup(bytea,bytea,text,bytea)'::regprocedure,'umnia_admin_signin'::regrole),
        ('admin_signin.finish_password_key(bytea,bytea,text,bytea,bytea,bytea,bigint,bigint,bytea,bytea,bytea)'::regprocedure,'umnia_admin_signin'::regrole),
        ('admin_signin.is_password_key_session(bytea)'::regprocedure,'umnia_admin_signin'::regrole),
        ('admin_signin.clear_password_profile()'::regprocedure,NULL::regrole),
        ('admin_signin.finish_verified_login(bytea,bytea,text,bytea,bytea,bytea,bigint,bigint,bytea,bytea,bytea,boolean)'::regprocedure,NULL::regrole)
    ) v(proc,login) LOOP
        EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',f.proc);
        IF f.login IS NOT NULL THEN EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO %s',f.proc,f.login); END IF;
        IF EXISTS (SELECT FROM pg_proc p WHERE p.oid=f.proc AND (p.proowner<>own OR EXISTS (
            SELECT FROM aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE a.grantee<>own AND (a.grantee IS DISTINCT FROM f.login OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected password profile function privileges'; END IF;
    END LOOP;
END $access$;
