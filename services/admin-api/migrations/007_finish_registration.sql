RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_redemption.finish_registration(uuid,bytea,bytea,bytea,bytea,bigint)') IS NULL AS install_finish
\gset
\if :install_finish
ALTER TABLE admin_redemption.bindings
    ADD COLUMN primary_credential bytea REFERENCES admin_auth.credentials(credential_id),
    ADD COLUMN spare_credential bytea REFERENCES admin_auth.credentials(credential_id);
\else
DO $retained$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='admin_redemption.bindings'::regclass
        AND tgname='revoke_bound_credentials' AND tgenabled IN ('O','A')
        AND tgfoid='admin_redemption.revoke_bound_credentials()'::regprocedure)
    THEN RAISE EXCEPTION 'Missing or disabled recovery credential revocation trigger'; END IF;
END $retained$;
\endif

CREATE OR REPLACE FUNCTION admin_redemption.revoke_bound_credentials() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    UPDATE admin_auth.credentials SET revoked_at = clock_timestamp()
        WHERE principal_id = OLD.principal_id AND credential_id IN (OLD.primary_credential, OLD.spare_credential)
          AND revoked_at IS NULL;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.revoke_bound_credentials() FROM PUBLIC;
CREATE OR REPLACE TRIGGER revoke_bound_credentials AFTER DELETE ON admin_redemption.bindings FOR EACH ROW
    EXECUTE FUNCTION admin_redemption.revoke_bound_credentials();

CREATE OR REPLACE FUNCTION admin_redemption.finish_registration(case_id uuid, session_digest bytea, challenge_digest bytea,
    credential_id bytea, public_key_cose bytea, sign_count bigint)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    principal uuid;
BEGIN
    principal := admin_redemption.recovery_principal($1, $2);
    IF principal IS NULL OR $3 IS NULL OR octet_length($3) <> 32
       OR $4 IS NULL OR octet_length($4) NOT BETWEEN 1 AND 1023
       OR $5 IS NULL OR octet_length($5) NOT BETWEEN 1 AND 1024
       OR $6 IS NULL OR $6 NOT BETWEEN 0 AND 4294967295 THEN RETURN false; END IF;

    PERFORM FROM admin_auth.principals p WHERE p.id = principal FOR UPDATE;
    -- Serialize attempts to reuse one canonical public key under different IDs or principals.
    PERFORM pg_advisory_xact_lock(hashtextextended(encode(sha256($5), 'hex'), 0));
    IF admin_redemption.recovery_principal($1, $2) IS DISTINCT FROM principal OR NOT EXISTS (
        SELECT FROM admin_redemption.bindings b WHERE b.principal_id = principal AND b.case_id = $1
            AND b.session_digest = $2 AND b.registration_digest = $3
            AND b.registration_expires_at > clock_timestamp() AND b.spare_credential IS NULL)
       OR EXISTS (SELECT FROM admin_auth.credentials c WHERE c.public_key_cose = $5)
    THEN RETURN false; END IF;

    INSERT INTO admin_auth.credentials(credential_id, principal_id, public_key_cose, sign_count)
        VALUES ($4, principal, $5, $6) ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN RETURN false; END IF;
    UPDATE admin_redemption.bindings b SET registration_digest = NULL, registration_expires_at = NULL,
        primary_credential = coalesce(b.primary_credential, $4),
        spare_credential = CASE WHEN b.primary_credential IS NOT NULL THEN $4 END
        WHERE b.principal_id = principal;
    INSERT INTO admin_auth.audit_events(operator_identity, target_principal_id, action, outcome, correlation_id)
        VALUES (session_user, principal, 'restore_credential_registered', 'success', $1);
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.finish_registration(uuid,bytea,bytea,bytea,bytea,bigint) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.finish_registration(uuid,bytea,bytea,bytea,bytea,bigint) TO umnia_admin_redeemer;

DO $verify$
DECLARE
    fn record;
BEGIN
    FOR fn IN SELECT * FROM (VALUES
        ('admin_redemption.finish_registration(uuid,bytea,bytea,bytea,bytea,bigint)'::regprocedure, true),
        ('admin_redemption.revoke_bound_credentials()'::regprocedure, false)
    ) v(proc, callable) LOOP
        IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                   WHERE p.oid = fn.proc AND (p.proowner <> 'umnia_admin_migrator'::regrole OR
                   (a.grantee <> p.proowner AND (NOT fn.callable OR a.grantee <> 'umnia_admin_redeemer'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected registration finish owner or privileges'; END IF;
    END LOOP;
END $verify$;
