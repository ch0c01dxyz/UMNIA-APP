RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- NULL proof reads the count. A valid proof revokes only other live sessions.
CREATE OR REPLACE FUNCTION admin_signin.other_sessions(session_digest bytea, csrf_digest bytea)
RETURNS integer LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    total integer;
    checked timestamptz;
BEGIN
    PERFORM admin_signin.require_login();
    -- Serialize competing requests before acquiring either caller's session lock.
    IF $2 IS NOT NULL THEN
        PERFORM pg_advisory_xact_lock(hashtextextended('umnia_admin:other-sessions', 0));
    END IF;
    principal := admin_signin.lock_session($1);
    IF principal IS NULL THEN RETURN NULL; END IF;
    checked := clock_timestamp();
    IF $2 IS NULL THEN
        SELECT count(*) INTO total FROM admin_auth.sessions s
            JOIN admin_auth.principals p ON p.id=s.principal_id AND p.authorization_version=s.authorization_version
            JOIN admin_signin.session_keys k ON k.session_digest=s.session_digest
            JOIN admin_auth.credentials c ON c.credential_id=k.credential_id AND c.principal_id=p.id
            WHERE s.principal_id=principal AND s.session_digest<>$1 AND s.revoked_at IS NULL
              AND s.idle_expires_at>checked AND s.expires_at>checked
              AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL;
        RETURN total;
    END IF;
    IF NOT EXISTS (SELECT FROM admin_signin.session_keys k WHERE k.session_digest=$1 AND k.csrf_digest=$2)
        THEN RETURN NULL; END IF;
    UPDATE admin_auth.sessions s SET revoked_at=checked
        FROM admin_auth.principals p,admin_signin.session_keys k,admin_auth.credentials c
        WHERE s.principal_id=principal AND s.session_digest<>$1 AND s.revoked_at IS NULL
          AND s.idle_expires_at>checked AND s.expires_at>checked
          AND p.id=s.principal_id AND p.authorization_version=s.authorization_version
          AND k.session_digest=s.session_digest AND c.credential_id=k.credential_id
          AND c.principal_id=p.id AND c.verified_at IS NOT NULL AND c.revoked_at IS NULL;
    GET DIAGNOSTICS total = ROW_COUNT;
    IF total>0 THEN
        INSERT INTO admin_auth.audit_events(actor_principal_id,target_principal_id,action,outcome,correlation_id,reason)
            VALUES (principal,principal,'other_sessions_revoked','success',gen_random_uuid(),format('count: %s',total));
    END IF;
    RETURN total;
END $$;

REVOKE ALL ON FUNCTION admin_signin.other_sessions(bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_signin.other_sessions(bytea,bytea) TO umnia_admin_signin;
