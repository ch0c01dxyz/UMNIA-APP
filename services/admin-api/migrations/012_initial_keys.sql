RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regclass('admin_initial.staged_keys') IS NULL AS install_initial_keys
\gset
\if :install_initial_keys
CREATE TABLE admin_initial.staged_keys (
    grant_digest bytea NOT NULL REFERENCES admin_initial.redemptions(grant_digest) ON DELETE CASCADE,
    slot smallint NOT NULL CHECK (slot IN (1,2)),
    credential_id bytea UNIQUE NOT NULL CHECK (octet_length(credential_id) BETWEEN 1 AND 1023),
    public_key_cose bytea UNIQUE NOT NULL CHECK (octet_length(public_key_cose) BETWEEN 1 AND 1024),
    sign_count bigint NOT NULL CHECK (sign_count BETWEEN 0 AND 4294967295),
    verified_at timestamptz,
    retired_at timestamptz,
    PRIMARY KEY (grant_digest,slot)
);
ALTER TABLE admin_initial.redemptions
    ADD COLUMN challenge_digest bytea CHECK (octet_length(challenge_digest)=32 AND challenge_digest<>session_digest),
    ADD COLUMN challenge_purpose text CHECK (challenge_purpose IN ('register','prove')),
    ADD COLUMN challenge_expires_at timestamptz,
    ADD CHECK (num_nonnulls(challenge_digest,challenge_purpose,challenge_expires_at) IN (0,3));
\endif

-- Recovery registration already takes the bigint public-key lock. Take it first on
-- both paths, then lock the ID in PostgreSQL's separate two-integer advisory space.
CREATE OR REPLACE FUNCTION admin_initial.lock_key(credential_id bytea, public_key_cose bytea)
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtextextended(encode(sha256($2),'hex'),0));
    PERFORM pg_advisory_xact_lock(1249555545,hashtext(encode($1,'hex')));
END $$;
REVOKE ALL ON FUNCTION admin_initial.lock_key(bytea,bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_initial.reserve_admin_key() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_initial.lock_key(NEW.credential_id,NEW.public_key_cose);
    IF EXISTS (SELECT FROM admin_initial.staged_keys k WHERE k.credential_id=NEW.credential_id OR k.public_key_cose=NEW.public_key_cose)
    THEN RETURN NULL; END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION admin_initial.reserve_admin_key() FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_initial.retire_staged_keys() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    UPDATE admin_initial.staged_keys SET retired_at=NEW.revoked_at WHERE grant_digest=NEW.grant_digest AND retired_at IS NULL;
    UPDATE admin_initial.redemptions SET challenge_digest=NULL, challenge_purpose=NULL, challenge_expires_at=NULL
        WHERE grant_digest=NEW.grant_digest AND challenge_digest IS NOT NULL;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_initial.retire_staged_keys() FROM PUBLIC;

\if :install_initial_keys
CREATE TRIGGER reserve_admin_key BEFORE INSERT OR UPDATE OF credential_id,public_key_cose ON admin_auth.credentials
    FOR EACH ROW EXECUTE FUNCTION admin_initial.reserve_admin_key();
CREATE TRIGGER retire_staged_keys AFTER UPDATE OF revoked_at ON admin_auth.enrollment_grants FOR EACH ROW
    WHEN (NEW.purpose='enroll' AND OLD.revoked_at IS NULL AND NEW.revoked_at IS NOT NULL)
    EXECUTE FUNCTION admin_initial.retire_staged_keys();
\else
DO $triggers$ BEGIN
    IF EXISTS (SELECT FROM (VALUES
        ('admin_auth.credentials'::regclass,'reserve_admin_key','admin_initial.reserve_admin_key()'::regprocedure),
        ('admin_auth.enrollment_grants'::regclass,'retire_staged_keys','admin_initial.retire_staged_keys()'::regprocedure)
    ) v(tbl,name,proc) WHERE NOT EXISTS (SELECT FROM pg_trigger t WHERE t.tgrelid=v.tbl AND t.tgname=v.name
        AND t.tgfoid=v.proc AND t.tgenabled IN ('O','A')))
    THEN RAISE EXCEPTION 'Missing or disabled initial key staging trigger'; END IF;
END $triggers$;
\endif

CREATE OR REPLACE FUNCTION admin_initial.lock_principal(session_digest bytea) RETURNS uuid
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    principal := admin_initial.enrollment_principal($1);
    IF principal IS NULL THEN RETURN NULL; END IF;
    PERFORM FROM admin_auth.principals p WHERE p.id=principal FOR UPDATE;
    RETURN admin_initial.enrollment_principal($1);
END $$;
REVOKE ALL ON FUNCTION admin_initial.lock_principal(bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_initial.begin_registration(session_digest bytea, challenge_digest bytea)
RETURNS TABLE(user_handle bytea, exclude_id bytea) LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    receipt bytea;
BEGIN
    IF principal IS NULL OR $2 IS NULL OR octet_length($2)<>32 OR $2=$1 THEN RETURN; END IF;
    UPDATE admin_initial.redemptions r SET challenge_digest=$2, challenge_purpose='register',
        challenge_expires_at=least(r.expires_at,clock_timestamp()+interval '5 minutes')
        WHERE r.session_digest=$1 AND r.expires_at>clock_timestamp() AND r.challenge_digest IS DISTINCT FROM $2
          AND NOT EXISTS (SELECT FROM admin_initial.staged_keys k WHERE k.grant_digest=r.grant_digest AND k.slot=2)
        RETURNING r.grant_digest INTO receipt;
    IF NOT FOUND THEN RETURN; END IF;
    RETURN QUERY SELECT p.user_handle,k.credential_id FROM admin_auth.principals p
        LEFT JOIN admin_initial.staged_keys k ON k.grant_digest=receipt AND k.slot=1 WHERE p.id=principal;
END $$;

CREATE OR REPLACE FUNCTION admin_initial.finish_registration(session_digest bytea, challenge_digest bytea,
    credential_id bytea, public_key_cose bytea, sign_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    receipt bytea;
BEGIN
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) NOT BETWEEN 1 AND 1023
       OR $4 IS NULL OR octet_length($4) NOT BETWEEN 1 AND 1024 OR $5 IS NULL OR $5 NOT BETWEEN 0 AND 4294967295
    THEN RETURN false; END IF;
    PERFORM admin_initial.lock_key($3,$4);
    UPDATE admin_initial.redemptions r SET challenge_digest=NULL,challenge_purpose=NULL,challenge_expires_at=NULL
        WHERE r.session_digest=$1 AND r.challenge_digest=$2 AND r.challenge_purpose='register'
          AND r.challenge_expires_at>clock_timestamp() RETURNING r.grant_digest INTO receipt;
    IF NOT FOUND OR EXISTS (SELECT FROM admin_auth.credentials c WHERE c.credential_id=$3 OR c.public_key_cose=$4)
    THEN RETURN false; END IF;
    INSERT INTO admin_initial.staged_keys(grant_digest,slot,credential_id,public_key_cose,sign_count)
        SELECT receipt,coalesce(max(k.slot),0)+1,$3,$4,$5 FROM admin_initial.staged_keys k WHERE k.grant_digest=receipt
        HAVING count(*)<2 ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN false; END IF;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'initial_credential_registered','success',gen_random_uuid());
    RETURN true;
END $$;

CREATE OR REPLACE FUNCTION admin_initial.next_proof_key(receipt bytea) RETURNS bytea
LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT k.credential_id FROM admin_initial.staged_keys k WHERE k.grant_digest=$1
      AND k.verified_at IS NULL AND k.retired_at IS NULL AND EXISTS (
        SELECT FROM admin_initial.staged_keys spare WHERE spare.grant_digest=$1 AND spare.slot=2 AND spare.retired_at IS NULL)
    ORDER BY k.slot LIMIT 1
$$;
REVOKE ALL ON FUNCTION admin_initial.next_proof_key(bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_initial.begin_proof(session_digest bytea, challenge_digest bytea)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    target bytea;
BEGIN
    IF principal IS NULL OR $2 IS NULL OR octet_length($2)<>32 OR $2=$1 THEN RETURN NULL; END IF;
    UPDATE admin_initial.redemptions r SET challenge_digest=$2,challenge_purpose='prove',
        challenge_expires_at=least(r.expires_at,clock_timestamp()+interval '5 minutes')
        WHERE r.session_digest=$1 AND r.expires_at>clock_timestamp() AND r.challenge_digest IS DISTINCT FROM $2
          AND admin_initial.next_proof_key(r.grant_digest) IS NOT NULL
        RETURNING admin_initial.next_proof_key(r.grant_digest) INTO target;
    RETURN target;
END $$;

CREATE OR REPLACE FUNCTION admin_initial.proof_key(session_digest bytea, challenge_digest bytea, credential_id bytea)
RETURNS TABLE(public_key_cose bytea,user_handle bytea) LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.enrollment_principal($1);
BEGIN
    RETURN QUERY SELECT k.public_key_cose,p.user_handle FROM admin_initial.redemptions r
        JOIN admin_auth.principals p ON p.id=r.principal_id JOIN admin_initial.staged_keys k ON k.grant_digest=r.grant_digest
        WHERE r.session_digest=$1 AND p.id=principal AND r.challenge_digest=$2 AND r.challenge_purpose='prove'
          AND r.challenge_expires_at>clock_timestamp() AND k.credential_id=$3 AND k.credential_id=admin_initial.next_proof_key(r.grant_digest);
END $$;

CREATE OR REPLACE FUNCTION admin_initial.finish_proof(session_digest bytea, challenge_digest bytea, credential_id bytea, new_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid := admin_initial.lock_principal($1);
    receipt bytea;
BEGIN
    IF principal IS NULL OR $4 IS NULL OR $4 NOT BETWEEN 0 AND 4294967295 THEN RETURN false; END IF;
    UPDATE admin_initial.redemptions r SET challenge_digest=NULL,challenge_purpose=NULL,challenge_expires_at=NULL
        WHERE r.session_digest=$1 AND r.challenge_digest=$2 AND r.challenge_purpose='prove'
          AND r.challenge_expires_at>clock_timestamp() AND $3=admin_initial.next_proof_key(r.grant_digest)
        RETURNING r.grant_digest INTO receipt;
    IF NOT FOUND THEN RETURN false; END IF;
    UPDATE admin_initial.staged_keys k SET verified_at=clock_timestamp(),sign_count=$4
        WHERE k.grant_digest=receipt AND k.credential_id=$3 AND k.retired_at IS NULL AND k.verified_at IS NULL
          AND ((k.sign_count=0 AND $4=0) OR $4>k.sign_count);
    IF NOT FOUND THEN
        INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id,reason)
            VALUES (session_user,principal,'initial_credential_proof','failure',gen_random_uuid(),'signature counter did not advance');
        RETURN false;
    END IF;
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,principal,'initial_credential_verified','success',gen_random_uuid());
    RETURN true;
END $$;

DO $privileges$
DECLARE
    tbl regclass := 'admin_initial.staged_keys'::regclass;
    owner_id oid := 'umnia_admin_migrator'::regrole;
    fn record;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c, LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected staged key table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_initial.lock_key(bytea,bytea)'::regprocedure,false),
        ('admin_initial.reserve_admin_key()'::regprocedure,false),
        ('admin_initial.retire_staged_keys()'::regprocedure,false),
        ('admin_initial.lock_principal(bytea)'::regprocedure,false),
        ('admin_initial.next_proof_key(bytea)'::regprocedure,false),
        ('admin_initial.begin_registration(bytea,bytea)'::regprocedure,true),
        ('admin_initial.finish_registration(bytea,bytea,bytea,bytea,bigint)'::regprocedure,true),
        ('admin_initial.begin_proof(bytea,bytea)'::regprocedure,true),
        ('admin_initial.proof_key(bytea,bytea,bytea)'::regprocedure,true),
        ('admin_initial.finish_proof(bytea,bytea,bytea,bigint)'::regprocedure,true)
    ) v(proc,callable) LOOP
        IF fn.callable THEN
            EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn.proc);
            EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO umnia_admin_initial_redeemer',fn.proc);
        END IF;
        IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE p.oid=fn.proc AND (p.proowner<>owner_id OR (a.grantee<>owner_id
            AND (NOT fn.callable OR a.grantee<>'umnia_admin_initial_redeemer'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected initial staging function owner or privileges'; END IF;
    END LOOP;
END $privileges$;
