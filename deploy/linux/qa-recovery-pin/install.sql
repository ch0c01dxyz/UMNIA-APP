-- Optional, manually installed only on the isolated Linux recovery QA VM.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL search_path = pg_catalog, pg_temp;
DO $$
BEGIN
    IF current_database() <> 'umnia_admin' OR trim(pg_read_file('/etc/hostname'), E' \r\n') <> 'umnia-acc' THEN
        RAISE EXCEPTION 'Expected the umnia-acc Linux QA host and Admin database';
    END IF;
END $$;
SET LOCAL ROLE umnia_admin_migrator;

CREATE TABLE IF NOT EXISTS admin_issuance.vm_pin_requests (
    case_id uuid PRIMARY KEY REFERENCES admin_issuance.current_restore(case_id) ON DELETE CASCADE,
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    browser_binding bytea NOT NULL CHECK (octet_length(browser_binding) = 32),
    expires_at timestamptz NOT NULL,
    failures smallint NOT NULL DEFAULT 0 CHECK (failures BETWEEN 0 AND 5),
    verifier bytea CHECK (octet_length(verifier) = 32),
    grant_digest bytea REFERENCES admin_auth.enrollment_grants(grant_digest) ON DELETE CASCADE,
    CHECK ((verifier IS NULL) = (grant_digest IS NULL))
);
REVOKE ALL ON admin_issuance.vm_pin_requests FROM PUBLIC;

-- An operator's new approval supersedes even an unissued request by an old browser.
CREATE OR REPLACE FUNCTION admin_issuance.reset_vm_pin() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    DELETE FROM admin_issuance.vm_pin_requests WHERE principal_id = NEW.principal_id;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION admin_issuance.reset_vm_pin() FROM PUBLIC;
CREATE OR REPLACE TRIGGER reset_vm_pin AFTER INSERT OR UPDATE ON admin_issuance.approvals
    FOR EACH ROW EXECUTE FUNCTION admin_issuance.reset_vm_pin();

CREATE OR REPLACE FUNCTION admin_redemption.vm_pin_request(target_case uuid, binding bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    candidates uuid[];
    approval_expiry timestamptz;
BEGIN
    PERFORM admin_redemption.require_redeemer();
    IF binding IS NULL OR octet_length(binding) <> 32 THEN RETURN false; END IF;
    IF EXISTS (SELECT FROM admin_issuance.vm_pin_requests r WHERE r.case_id = target_case
               AND r.browser_binding = binding AND r.expires_at > clock_timestamp() AND r.failures < 5)
    THEN RETURN true; END IF;
    SELECT array_agg(a.principal_id) INTO candidates FROM admin_issuance.approvals a
        WHERE a.case_id = target_case AND a.expires_at > clock_timestamp();
    IF cardinality(candidates) IS DISTINCT FROM 1 THEN RETURN false; END IF;
    -- Approval, issuance and redemption serialize on the disabled principal first.
    PERFORM FROM admin_auth.principals WHERE id = candidates[1] AND status = 'disabled' FOR UPDATE;
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT a.expires_at INTO approval_expiry FROM admin_issuance.approvals a
        WHERE a.case_id = target_case AND a.principal_id = candidates[1] AND a.expires_at > clock_timestamp();
    IF NOT FOUND THEN RETURN false; END IF;
    DELETE FROM admin_issuance.vm_pin_requests WHERE case_id = target_case AND expires_at <= clock_timestamp();
    INSERT INTO admin_issuance.vm_pin_requests(case_id, principal_id, browser_binding, expires_at)
        VALUES (target_case, candidates[1], binding, approval_expiry) ON CONFLICT DO NOTHING;
    RETURN EXISTS (SELECT FROM admin_issuance.vm_pin_requests r WHERE r.case_id = target_case
                   AND r.browser_binding = binding AND r.expires_at > clock_timestamp() AND r.failures < 5);
END $$;
REVOKE ALL ON FUNCTION admin_redemption.vm_pin_request(uuid,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.vm_pin_request(uuid,bytea) TO umnia_admin_redeemer;

CREATE OR REPLACE FUNCTION admin_recovery.vm_pin_binding(target_case uuid, principal uuid)
RETURNS bytea LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_issuance.check_request(target_case, principal, 'umnia_admin_grant_issuer', 'umnia_issue_');
    IF coalesce(SYSTEM_USER, '') NOT IN ('peer:root', 'scram-sha-256:' || session_user) THEN
        RAISE EXCEPTION 'Authenticated issuer connection required' USING ERRCODE = '42501';
    END IF;
    RETURN (SELECT r.browser_binding FROM admin_issuance.vm_pin_requests r
            JOIN admin_issuance.approvals a USING (principal_id, case_id)
            WHERE r.case_id = target_case AND r.principal_id = principal AND r.grant_digest IS NULL
              AND r.expires_at = a.expires_at AND r.expires_at > clock_timestamp());
END $$;
REVOKE ALL ON FUNCTION admin_recovery.vm_pin_binding(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.vm_pin_binding(uuid,uuid) TO umnia_admin_grant_issuer;

CREATE OR REPLACE FUNCTION admin_recovery.vm_pin_issue(target_case uuid, principal uuid, binding bytea, pin_verifier bytea)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    underlying_digest bytea;
BEGIN
    IF binding IS NULL OR pin_verifier IS NULL OR octet_length(pin_verifier) <> 32
       OR admin_recovery.vm_pin_binding(target_case, principal) IS DISTINCT FROM binding THEN
        RAISE EXCEPTION 'Fresh approved browser request required';
    END IF;
    -- Only the owner knows this independent digest. A candidate PIN verifier cannot
    -- be passed directly to legacy redemption to bypass the attempt counter.
    underlying_digest := sha256(uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()));
    PERFORM admin_recovery.issue_restore_grant(target_case, principal, underlying_digest);
    UPDATE admin_issuance.vm_pin_requests SET verifier = pin_verifier, grant_digest = underlying_digest,
        expires_at = (SELECT g.expires_at FROM admin_auth.enrollment_grants g WHERE g.grant_digest = underlying_digest)
        WHERE case_id = target_case AND principal_id = principal AND browser_binding = binding AND grant_digest IS NULL;
    IF NOT FOUND THEN RAISE EXCEPTION 'Browser request changed'; END IF;
END $$;
REVOKE ALL ON FUNCTION admin_recovery.vm_pin_issue(uuid,uuid,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.vm_pin_issue(uuid,uuid,bytea,bytea) TO umnia_admin_grant_issuer;

CREATE OR REPLACE FUNCTION admin_redemption.vm_pin_redeem(target_case uuid, binding bytea, candidate bytea, session_digest bytea)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    request admin_issuance.vm_pin_requests%ROWTYPE;
BEGIN
    PERFORM admin_redemption.require_redeemer();
    IF candidate IS NULL OR octet_length(candidate) <> 32 OR session_digest IS NULL OR octet_length(session_digest) <> 32
    THEN RETURN false; END IF;
    PERFORM FROM admin_auth.principals p JOIN admin_issuance.vm_pin_requests r ON p.id = r.principal_id
        WHERE r.case_id = target_case AND r.browser_binding = binding AND p.status = 'disabled' FOR UPDATE OF p;
    IF NOT FOUND THEN RETURN false; END IF;
    SELECT * INTO request FROM admin_issuance.vm_pin_requests WHERE case_id = target_case AND browser_binding = binding
        AND expires_at > clock_timestamp() AND failures < 5 AND grant_digest IS NOT NULL FOR UPDATE;
    IF NOT FOUND THEN RETURN false; END IF;
    IF request.verifier <> candidate THEN
        UPDATE admin_issuance.vm_pin_requests SET failures = failures + 1 WHERE case_id = target_case;
        IF request.failures = 4 THEN
            UPDATE admin_auth.enrollment_grants SET revoked_at = clock_timestamp()
                WHERE grant_digest = request.grant_digest AND consumed_at IS NULL AND revoked_at IS NULL;
        END IF;
        RETURN false;
    END IF;
    IF admin_redemption.redeem_restore_grant(target_case, request.grant_digest, session_digest) IS DISTINCT FROM request.principal_id
    THEN RETURN false; END IF;
    DELETE FROM admin_issuance.vm_pin_requests WHERE case_id = target_case;
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_redemption.vm_pin_redeem(uuid,bytea,bytea,bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_redemption.vm_pin_redeem(uuid,bytea,bytea,bytea) TO umnia_admin_redeemer;
COMMIT;
