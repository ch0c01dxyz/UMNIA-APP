-- Disposable fixture. Run as bootstrap, with issuer_host pointing to a SCRAM endpoint.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''6f9db815-af77-4038-861d-bf5b528a8750'''
\set unregistered '''8db68044-7f32-49e8-9a8f-0ad0762ab567'''
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption = 'scram-sha-256';
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_redeemer' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Initial grant test requires an empty disposable Admin instance'; END IF;
END $$;
ALTER ROLE umnia_admin_redeemer LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_initial_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_initial_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_grant_issuer TO umnia_issue_initial_ci;
GRANT umnia_admin_enrollment TO umnia_enroll_initial_ci;
CREATE FUNCTION public.fixture_initial_denied(principal uuid, digest bytea, reason text)
RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    BEGIN
        PERFORM admin_recovery.issue_initial_grant(principal,digest);
    EXCEPTION WHEN raise_exception OR insufficient_privilege THEN
        IF SQLERRM=reason THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Unexpected success issuing initial enrollment grant';
END $$;
DO $$ BEGIN
    IF EXISTS (SELECT FROM (VALUES ('umnia_admin'), ('umnia_admin_enrollment'), ('umnia_admin_recovery'),
        ('umnia_admin_redeemer')) v(role_name)
        WHERE has_function_privilege(v.role_name,'admin_recovery.issue_initial_grant(uuid,bytea)','EXECUTE'))
    THEN RAISE EXCEPTION 'Unexpected initial enrollment grant privilege'; END IF;
END $$;
SET SESSION AUTHORIZATION umnia_issue_initial_ci;
SELECT public.fixture_initial_denied(:staff,sha256('denied'),'Dedicated authenticated operator connection required');
RESET SESSION AUTHORIZATION;
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role)
    VALUES (:unregistered,sha256('unregistered fixture'),'Unregistered fixture','PLATFORM_OWNER');
\connect umnia_admin umnia_issue_initial_ci :issuer_host
\set unavailable '''Initial enrollment unavailable for this principal'''
SELECT public.fixture_initial_denied(:unregistered,sha256('denied'),:unavailable);
SELECT public.fixture_initial_denied(:staff,sha256('denied'),:unavailable);
\connect umnia_admin umnia_enroll_initial_ci :issuer_host
SELECT admin_provision.register_pending(:staff,'Initial grant fixture',sha256('registered fixture'),'fixture case');
\connect umnia_admin umnia_issue_initial_ci :issuer_host
SELECT public.fixture_initial_denied(:staff,'x'::bytea,'Invalid grant digest');
SELECT admin_recovery.issue_initial_grant(:staff,sha256('initial code'));
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.issue_initial_grant('6f9db815-af77-4038-861d-bf5b528a8750',sha256('initial code'));
    EXCEPTION WHEN unique_violation THEN RETURN;
    END;
    RAISE EXCEPTION 'Duplicate digest accepted';
END $$;
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE grant_digest=sha256('initial code')
        AND purpose='enroll' AND revoked_at IS NULL AND consumed_at IS NULL AND expires_at-issued_at=interval '10 minutes')
    THEN RAISE EXCEPTION 'Wrong grant lifetime, purpose or collision rollback'; END IF;
END $$;
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_issue_initial_ci
\setenv PGDATABASE umnia_admin
\! set -eu; issue() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT admin_recovery.issue_initial_grant('6f9db815-af77-4038-861d-bf5b528a8750',sha256('$1')); SELECT pg_sleep(0.2); COMMIT"; }; issue race_a & pid=$!; issue race_b && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent issuance failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
DO $$ BEGIN
    IF (SELECT count(*) FROM admin_auth.enrollment_grants WHERE principal_id='6f9db815-af77-4038-861d-bf5b528a8750'
        AND revoked_at IS NULL AND consumed_at IS NULL) <> 1
       OR EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE grant_digest=sha256('initial code') AND revoked_at IS NULL)
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE target_principal_id='6f9db815-af77-4038-861d-bf5b528a8750'
           AND operator_identity='umnia_issue_initial_ci' AND action='initial_grant_issued' AND outcome='success') <> 3
       OR NOT EXISTS (SELECT FROM admin_auth.principals WHERE id='6f9db815-af77-4038-861d-bf5b528a8750'
           AND status='pending' AND authorization_version=1)
       OR EXISTS (SELECT FROM admin_redemption.bindings WHERE principal_id='6f9db815-af77-4038-861d-bf5b528a8750')
    THEN RAISE EXCEPTION 'Initial issuance retry changed unrelated state or produced duplicate live codes'; END IF;
END $$;
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,revoked_at)
    VALUES (sha256('initial fixture id'),:staff,sha256('initial fixture key'),now());
\connect umnia_admin umnia_issue_initial_ci :issuer_host
SELECT public.fixture_initial_denied(:staff,sha256('denied'),:unavailable);
\connect umnia_admin :bootstrap_user :bootstrap_host
DELETE FROM admin_auth.credentials WHERE principal_id=:staff;
UPDATE admin_auth.enrollment_grants SET consumed_at=now() WHERE principal_id=:staff AND revoked_at IS NULL;
\connect umnia_admin umnia_issue_initial_ci :issuer_host
SELECT public.fixture_initial_denied(:staff,sha256('denied'),:unavailable);
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='disabled', authorization_version=authorization_version+1 WHERE id=:staff;
DO $$ BEGIN
    BEGIN UPDATE admin_auth.principals SET status='pending' WHERE id='6f9db815-af77-4038-861d-bf5b528a8750';
    EXCEPTION WHEN raise_exception THEN
        IF SQLERRM='An existing Admin identity cannot return to pending' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Disabled principal reset to pending';
END $$;
-- Make all legacy recovery predicates except purpose true on this disposable
-- fixture to ensure even a wrongly linked initial grant cannot be redeemed.
UPDATE admin_auth.enrollment_grants SET consumed_at=NULL, revoked_at=NULL WHERE grant_digest=sha256('initial code');
\set restore_case '''9e08733d-4b71-49c1-ae40-6e28320fb138'''
INSERT INTO admin_issuance.current_restore(case_id) VALUES (:restore_case);
INSERT INTO admin_redemption.bindings(principal_id,case_id,authorization_version,grant_digest)
    SELECT id,:restore_case,authorization_version,sha256('initial code') FROM admin_auth.principals WHERE id=:staff;
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.redeem_restore_grant(:restore_case,sha256('initial code'),sha256('wrong flow')) IS NULL AS purpose_denied
\gset
\if :purpose_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Recovery redeemed an initial enrollment code'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
ALTER ROLE umnia_admin_redeemer NOLOGIN PASSWORD NULL;
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
BEGIN;
DROP FUNCTION public.fixture_initial_denied(uuid,bytea,text);
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE target_principal_id=:staff;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:unregistered);
DROP ROLE umnia_issue_initial_ci, umnia_enroll_initial_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
