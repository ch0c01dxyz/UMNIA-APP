RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

-- Pending identifies the first enrollment only. A former staff identity must
-- go through recovery even if its old credentials are all revoked.
CREATE OR REPLACE FUNCTION admin_issuance.prevent_pending_reset() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'An existing Admin identity cannot return to pending';
END $$;
REVOKE ALL ON FUNCTION admin_issuance.prevent_pending_reset() FROM PUBLIC;

SELECT to_regprocedure('admin_recovery.issue_initial_grant(uuid,bytea)') IS NULL AS install_initial
\gset
\if :install_initial
CREATE TRIGGER prevent_pending_reset BEFORE UPDATE OF status ON admin_auth.principals FOR EACH ROW
    WHEN (OLD.status <> 'pending' AND NEW.status = 'pending')
    EXECUTE FUNCTION admin_issuance.prevent_pending_reset();
\else
DO $retained$ BEGIN
    IF NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid='admin_auth.principals'::regclass
        AND tgname='prevent_pending_reset' AND tgenabled IN ('O','A')
        AND tgfoid='admin_issuance.prevent_pending_reset()'::regprocedure)
    THEN RAISE EXCEPTION 'Missing or disabled Admin initial enrollment status trigger'; END IF;
END $retained$;
\endif

CREATE OR REPLACE FUNCTION admin_recovery.issue_initial_grant(principal uuid, digest bytea)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    issued timestamptz;
BEGIN
    PERFORM admin_issuance.lock_activation('umnia_admin_grant_issuer', 'umnia_issue_', 'root');
    IF digest IS NULL OR octet_length(digest) <> 32 THEN RAISE EXCEPTION 'Invalid grant digest'; END IF;
    IF NOT EXISTS (SELECT FROM admin_auth.principals p WHERE p.id = $1 AND p.status = 'pending'
                   AND p.authorization_version = 1)
       OR NOT EXISTS (SELECT FROM admin_auth.audit_events e WHERE e.target_principal_id = $1
                   AND e.action = 'pending_principal_registered' AND e.outcome = 'success')
       OR EXISTS (SELECT FROM admin_auth.credentials c WHERE c.principal_id = $1)
       OR EXISTS (SELECT FROM admin_auth.enrollment_grants g WHERE g.principal_id = $1
                   AND (g.purpose = 'recover' OR g.consumed_at IS NOT NULL))
    THEN RAISE EXCEPTION 'Initial enrollment unavailable for this principal'; END IF;
    issued := clock_timestamp();
    UPDATE admin_auth.enrollment_grants g SET revoked_at = issued
        WHERE g.principal_id = $1 AND g.purpose = 'enroll' AND g.consumed_at IS NULL AND g.revoked_at IS NULL;
    INSERT INTO admin_auth.enrollment_grants(grant_digest, principal_id, purpose, issued_at, expires_at)
        VALUES ($2,$1,'enroll',issued,issued + interval '10 minutes');
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,$1,'initial_grant_issued','success',gen_random_uuid());
END $$;
REVOKE ALL ON FUNCTION admin_recovery.issue_initial_grant(uuid,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.issue_initial_grant(uuid,bytea) TO umnia_admin_grant_issuer;

DO $verify$
DECLARE
    fn record;
BEGIN
    FOR fn IN SELECT * FROM (VALUES
        ('admin_issuance.prevent_pending_reset()'::regprocedure, false),
        ('admin_recovery.issue_initial_grant(uuid,bytea)'::regprocedure, true)
    ) v(proc, callable) LOOP
        IF EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                   WHERE p.oid = fn.proc AND (p.proowner <> 'umnia_admin_migrator'::regrole OR
                   (a.grantee <> p.proowner AND (NOT fn.callable OR a.grantee <> 'umnia_admin_grant_issuer'::regrole OR a.is_grantable))))
        THEN RAISE EXCEPTION 'Unexpected initial grant function owner or privileges'; END IF;
    END LOOP;
END $verify$;
