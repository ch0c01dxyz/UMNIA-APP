RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_signin.begin_key_loss(bytea,bytea,bytea)') IS NULL AS install_key_loss
\gset
\if :install_key_loss
CREATE TABLE admin_signin.key_loss_challenges (
    challenge_digest bytea PRIMARY KEY CHECK (octet_length(challenge_digest)=32),
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    session_digest bytea NOT NULL REFERENCES admin_signin.session_keys(session_digest) ON DELETE CASCADE,
    csrf_digest bytea NOT NULL CHECK (octet_length(csrf_digest)=32),
    authorization_version bigint NOT NULL,
    surviving_credential bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    lost_credential bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    CHECK (surviving_credential<>lost_credential AND challenge_digest NOT IN (session_digest,csrf_digest)),
    CHECK (issued_at<expires_at AND expires_at<=issued_at+interval '5 minutes')
);
CREATE INDEX key_loss_principal_time ON admin_signin.key_loss_challenges(principal_id,issued_at);
\endif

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
          AND p.authorization_version=s.authorization_version AND s.idle_expires_at>clock_timestamp()
          AND s.expires_at>clock_timestamp() FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN NULL; END IF;
    PERFORM FROM admin_auth.credentials c WHERE c.principal_id=principal ORDER BY c.credential_id FOR UPDATE;
    IF admin_signin.lock_session($1) IS DISTINCT FROM principal THEN RETURN NULL; END IF;
    PERFORM FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2 FOR SHARE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN principal;
END $$;
REVOKE ALL ON FUNCTION admin_signin.lock_key_loss_session(bytea,bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_signin.begin_key_loss(session_digest bytea,csrf_digest bytea,challenge_digest bytea)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    survivor bytea;
    issued timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    IF $3 IS NULL OR octet_length($3)<>32 OR $3 IN ($1,$2) THEN RETURN NULL; END IF;
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN NULL; END IF;
    issued := clock_timestamp();
    DELETE FROM admin_signin.key_loss_challenges ch WHERE ch.principal_id=principal AND ch.issued_at<=issued-interval '5 minutes';
    IF (SELECT count(*) FROM admin_signin.key_loss_challenges ch WHERE ch.principal_id=principal AND ch.issued_at>issued-interval '1 minute')>=5
    THEN RETURN NULL; END IF;
    INSERT INTO admin_signin.key_loss_challenges(challenge_digest,principal_id,session_digest,csrf_digest,authorization_version,
        surviving_credential,lost_credential,issued_at,expires_at)
        SELECT $3,principal,$1,$2,s.authorization_version,k.credential_id,c.credential_id,issued,
            least(s.idle_expires_at,s.expires_at,issued+interval '5 minutes')
        FROM admin_auth.sessions s JOIN admin_signin.session_keys k ON k.session_digest=s.session_digest
        JOIN admin_auth.credentials c ON c.principal_id=s.principal_id AND c.credential_id<>k.credential_id
        WHERE s.session_digest=$1 AND s.idle_expires_at>issued AND s.expires_at>issued
          AND c.revoked_at IS NULL AND admin_issuance.verified_pair(principal,k.credential_id,c.credential_id)
        ON CONFLICT DO NOTHING RETURNING surviving_credential INTO survivor;
    IF NOT FOUND THEN RETURN NULL; END IF;
    UPDATE admin_signin.key_loss_challenges ch SET consumed_at=issued
        WHERE ch.session_digest=$1 AND ch.challenge_digest<>$3 AND ch.consumed_at IS NULL;
    RETURN survivor;
END $$;

CREATE OR REPLACE FUNCTION admin_signin.key_loss_key(session_digest bytea,csrf_digest bytea,challenge_digest bytea,credential_id bytea)
RETURNS TABLE(public_key_cose bytea,user_handle bytea,authorization_version bigint)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    RETURN QUERY SELECT c.public_key_cose,p.user_handle,p.authorization_version
        FROM admin_signin.key_loss_challenges ch JOIN admin_auth.principals p ON p.id=ch.principal_id
        JOIN admin_signin.session_keys k ON k.session_digest=ch.session_digest AND k.credential_id=ch.surviving_credential
        JOIN admin_auth.credentials c ON c.credential_id=ch.surviving_credential AND c.principal_id=p.id
        WHERE p.id=principal AND ch.authorization_version=p.authorization_version AND ch.session_digest=$1 AND ch.csrf_digest=$2
          AND ch.challenge_digest=$3 AND ch.surviving_credential=$4 AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp()
          AND admin_issuance.verified_pair(principal,ch.surviving_credential,ch.lost_credential);
END $$;

CREATE OR REPLACE FUNCTION admin_signin.finish_key_loss(session_digest bytea,csrf_digest bytea,challenge_digest bytea,
    credential_id bytea,expected_key bytea,expected_version bigint,new_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    challenge admin_signin.key_loss_challenges%ROWTYPE;
    credential admin_auth.credentials%ROWTYPE;
    failure text;
BEGIN
    PERFORM admin_signin.require_login();
    principal := admin_signin.lock_key_loss_session($1,$2);
    IF principal IS NULL THEN RETURN false; END IF;
    UPDATE admin_signin.key_loss_challenges ch SET consumed_at=clock_timestamp()
        WHERE ch.principal_id=principal AND ch.session_digest=$1 AND ch.csrf_digest=$2 AND ch.challenge_digest=$3
          AND ch.consumed_at IS NULL AND ch.expires_at>clock_timestamp() RETURNING ch.* INTO challenge;
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT c.* INTO credential FROM admin_auth.credentials c JOIN admin_signin.session_keys k ON k.credential_id=c.credential_id
        WHERE c.credential_id=$4 AND c.credential_id=challenge.surviving_credential AND c.principal_id=principal
          AND k.session_digest=$1 AND c.public_key_cose=$5 AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL;
    IF credential.credential_id IS NULL OR $6 IS DISTINCT FROM challenge.authorization_version
       OR $7 IS NULL OR $7 NOT BETWEEN 0 AND 4294967295 THEN failure := 'verification failed';
    ELSIF NOT ((credential.sign_count=0 AND $7=0) OR $7>credential.sign_count) THEN failure := 'signature counter did not advance';
    ELSIF NOT admin_auth.revoke_lost_key(principal,$6,challenge.surviving_credential,challenge.lost_credential) THEN
        failure := 'credential pair or authorization changed';
    END IF;
    IF failure IS NOT NULL THEN
        INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id,reason)
            VALUES (session_user,principal,'admin_key_loss_proof','failure',gen_random_uuid(),failure);
        RETURN false;
    END IF;
    UPDATE admin_auth.credentials c SET sign_count=$7 WHERE c.credential_id=challenge.surviving_credential;
    RETURN true;
END $$;

DO $privileges$
DECLARE
    tbl regclass := 'admin_signin.key_loss_challenges'::regclass;
    owner_id oid := 'umnia_admin_migrator'::regrole;
    fn record;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c,LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c,LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected key loss challenge table privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_signin.lock_key_loss_session(bytea,bytea)'::regprocedure,false),
        ('admin_signin.begin_key_loss(bytea,bytea,bytea)'::regprocedure,true),
        ('admin_signin.key_loss_key(bytea,bytea,bytea,bytea)'::regprocedure,true),
        ('admin_signin.finish_key_loss(bytea,bytea,bytea,bytea,bytea,bigint,bigint)'::regprocedure,true)
    ) v(proc,callable) LOOP
        IF fn.callable THEN
            EXECUTE format('REVOKE ALL ON FUNCTION %s FROM PUBLIC',fn.proc);
            EXECUTE format('GRANT EXECUTE ON FUNCTION %s TO umnia_admin_signin',fn.proc);
        END IF;
        IF EXISTS (SELECT FROM pg_proc p,LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
            WHERE p.oid=fn.proc AND (p.proowner<>owner_id OR (a.grantee<>owner_id
            AND (NOT fn.callable OR a.grantee<>'umnia_admin_signin'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected self-service key-loss function owner or privileges'; END IF;
    END LOOP;
END $privileges$;
