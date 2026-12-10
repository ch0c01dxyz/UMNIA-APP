RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- Replacing or deleting a recovery binding also discards its registration challenge.
SELECT to_regprocedure('admin_redemption.begin_registration(uuid,bytea,bytea)') IS NULL AS install_challenge
\gset
\if :install_challenge
ALTER TABLE admin_redemption.bindings
    ADD COLUMN registration_digest bytea CHECK (octet_length(registration_digest) = 32),
    ADD COLUMN registration_expires_at timestamptz,
    ADD CHECK ((registration_digest IS NULL) = (registration_expires_at IS NULL)),
    ADD CHECK (registration_digest IS NULL OR session_digest IS NOT NULL);
\endif

CREATE OR REPLACE FUNCTION admin_redemption.begin_registration(case_id uuid, session_digest bytea, challenge_digest bytea)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
    handle bytea;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) <> 32 OR $2 = $3 THEN RETURN NULL; END IF;

    -- Serialize with restore invalidation, approval, and another begin for this principal.
    SELECT p.user_handle INTO handle FROM admin_auth.principals p WHERE p.id = principal FOR UPDATE;
    IF admin_redemption.recovery_principal($1, $2) IS DISTINCT FROM principal THEN RETURN NULL; END IF;
    UPDATE admin_redemption.bindings b SET
        registration_digest = $3,
        registration_expires_at = least(b.expires_at, clock_timestamp() + interval '5 minutes')
        WHERE b.principal_id = principal AND b.case_id = $1 AND b.session_digest = $2
          AND b.expires_at > clock_timestamp() AND b.registration_digest IS DISTINCT FROM $3;
    IF NOT FOUND THEN RETURN NULL; END IF;
    RETURN handle;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.begin_registration(uuid,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.begin_registration(uuid,bytea,bytea) TO umnia_admin_redeemer;

DO $verify$
DECLARE
    fn regprocedure := 'admin_redemption.begin_registration(uuid,bytea,bytea)'::regprocedure;
BEGIN
    IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
               WHERE p.oid=fn AND (p.proowner <> 'umnia_admin_migrator'::regrole OR
                   (a.grantee <> p.proowner AND (a.grantee <> 'umnia_admin_redeemer'::regrole OR a.is_grantable))))
    THEN RAISE EXCEPTION 'Unexpected registration function owner or privileges'; END IF;
    PERFORM registration_digest, registration_expires_at FROM admin_redemption.bindings LIMIT 0;
END $verify$;
