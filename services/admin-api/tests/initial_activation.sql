-- Disposable Admin database. Use the same SCRAM endpoint as the initial-keys fixture.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''789deeb8-b0f3-4452-bcd1-c364bdaa7da0'''
\set other '''57d846c5-e535-4d55-acb0-5b92d5ebdbc6'''
\set restore_case '''2b963da9-d92b-4299-8946-225c9be014ef'''
\set bearer 'sha256(''activation bearer'')'
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_initial_redeemer' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Initial activation test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_initial_redeemer LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_activate_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_activate_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_activate_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_enrollment TO umnia_enroll_activate_ci;
GRANT umnia_admin_grant_issuer TO umnia_issue_activate_ci;
GRANT umnia_admin_recovery TO umnia_recover_activate_ci;
CREATE FUNCTION public.initial_activation_assert(ok boolean,message text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',message; END IF;
END $$;
SELECT public.initial_activation_assert(NOT EXISTS (SELECT FROM (VALUES ('umnia_admin'),('umnia_admin_redeemer'),
    ('umnia_admin_recovery'),('umnia_admin_enrollment'),('umnia_admin_grant_issuer')) v(role_name)
    WHERE has_function_privilege(role_name,'admin_initial.activate_enrollment(bytea)','EXECUTE')),'Unexpected activation privilege');
SET SESSION AUTHORIZATION umnia_admin_initial_redeemer;
DO $$ BEGIN
    BEGIN PERFORM admin_initial.activate_enrollment(NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN; END;
    RAISE EXCEPTION 'Unauthenticated initial activation accepted';
END $$;
RESET SESSION AUTHORIZATION;
\connect umnia_admin umnia_enroll_activate_ci :issuer_host
SELECT admin_provision.register_pending(:staff,'Activation',sha256('activation staff'),'fixture case');
SELECT admin_provision.register_pending(:other,'Other staff',sha256('other staff'),'fixture case');
\connect umnia_admin umnia_issue_activate_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('activation grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT admin_initial.redeem_initial_grant(sha256('activation grant'),:bearer);
SELECT public.initial_activation_assert(NOT admin_initial.activate_enrollment(:bearer)
    AND NOT admin_initial.activate_enrollment(sha256('other bearer')),'Unproven activation succeeded');
SELECT * FROM admin_initial.begin_registration(:bearer,sha256('reg1'));
SELECT admin_initial.finish_registration(:bearer,sha256('reg1'),sha256('id1'),sha256('key1'),10);
SELECT * FROM admin_initial.begin_registration(:bearer,sha256('reg2'));
SELECT admin_initial.finish_registration(:bearer,sha256('reg2'),sha256('id2'),sha256('key2'),0);
SELECT admin_initial.begin_proof(:bearer,sha256('proof1'));
SELECT admin_initial.finish_proof(:bearer,sha256('proof1'),sha256('id1'),11);
SELECT public.initial_activation_assert(NOT admin_initial.activate_enrollment(:bearer),'One proof activated account');
SELECT admin_initial.begin_proof(:bearer,sha256('proof2'));
SELECT admin_initial.finish_proof(:bearer,sha256('proof2'),sha256('id2'),0);
\connect umnia_admin :bootstrap_user :bootstrap_host
-- Fail the second canonical insertion once to exercise rollback of the first
-- credential and its reservation before racing two callers on the same receipt.
CREATE FUNCTION public.fixture_skip_spare() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$;
CREATE TRIGGER fixture_skip_spare BEFORE INSERT ON admin_auth.credentials FOR EACH ROW
    WHEN (NEW.credential_id=sha256('id2')) EXECUTE FUNCTION public.fixture_skip_spare();
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
DO $$ BEGIN
    BEGIN PERFORM admin_initial.activate_enrollment(sha256('activation bearer'));
    EXCEPTION WHEN raise_exception THEN
        IF SQLERRM='Initial credential promotion did not insert a credential' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Partial promotion unexpectedly committed';
END $$;
\connect umnia_admin :bootstrap_user :bootstrap_host
DROP TRIGGER fixture_skip_spare ON admin_auth.credentials;
DROP FUNCTION public.fixture_skip_spare();
SELECT public.initial_activation_assert(NOT EXISTS (SELECT FROM admin_auth.credentials)
    AND (SELECT count(*)=2 FROM admin_initial.staged_keys WHERE retired_at IS NULL AND verified_at IS NOT NULL)
    AND (SELECT status='pending' FROM admin_auth.principals WHERE id=:staff),'Partial promotion survived transaction rollback');
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_initial_redeemer
\setenv PGDATABASE umnia_admin
\! set -eu; activate() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT public.initial_activation_assert(admin_initial.activate_enrollment(sha256('activation bearer')),'Activation or retry failed'); SELECT pg_sleep(0.2); COMMIT;"; }; activate & pid=$!; activate && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent activation failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT public.initial_activation_assert((SELECT count(*)=2 FROM admin_initial.staged_keys k JOIN admin_auth.credentials c USING(credential_id)
    WHERE k.retired_at IS NOT NULL AND k.sign_count=c.sign_count AND k.public_key_cose=c.public_key_cose
       AND k.verified_at=c.verified_at AND c.principal_id=:staff AND c.revoked_at IS NULL)
    AND (SELECT status='active' AND authorization_version=2 FROM admin_auth.principals WHERE id=:staff)
    AND (SELECT status='pending' AND authorization_version=1 FROM admin_auth.principals WHERE id=:other)
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action='initial_principal_activated'
        AND outcome='success' AND operator_identity='umnia_admin_initial_redeemer')
    AND NOT EXISTS (SELECT FROM admin_auth.sessions) AND NOT EXISTS (SELECT FROM admin_redemption.bindings),
    'Promotion changed unrelated authority or lost credential data');
WITH reservation AS (INSERT INTO admin_auth.credentials(principal_id,credential_id,public_key_cose) VALUES
    (:other,sha256('new id'),sha256('key2')) RETURNING 1)
SELECT public.initial_activation_assert(NOT EXISTS (SELECT FROM reservation),'Promoted public key reservation lost');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_activation_assert(admin_initial.enrollment_principal(:bearer) IS NULL
    AND NOT EXISTS (SELECT FROM admin_initial.begin_registration(:bearer,sha256('after activation')))
    AND admin_initial.activate_enrollment(:bearer) AND NOT admin_initial.activate_enrollment(sha256('other bearer')),
    'Completed bearer retained enrollment authority or returned an incorrect result');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT expires_at AS original_expiry FROM admin_initial.redemptions WHERE session_digest=:bearer
\gset
UPDATE admin_initial.redemptions SET expires_at=clock_timestamp() WHERE session_digest=:bearer;
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_activation_assert(NOT admin_initial.activate_enrollment(:bearer),'Expired outcome receipt accepted');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_initial.redemptions SET expires_at=:'original_expiry' WHERE session_digest=:bearer;
UPDATE admin_auth.credentials SET revoked_at=clock_timestamp() WHERE credential_id=sha256('id2');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_activation_assert(NOT admin_initial.activate_enrollment(:bearer),'Outcome accepted a revoked spare');
\connect umnia_admin umnia_recover_activate_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_activation_assert(NOT admin_initial.activate_enrollment(:bearer),'Activation survived a new restore');
\connect umnia_admin :bootstrap_user :bootstrap_host
ALTER ROLE umnia_admin_initial_redeemer NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.initial_activation_assert(boolean,text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.credentials WHERE principal_id=:staff;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:staff,:other) OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_issue_activate_ci, umnia_recover_activate_ci, umnia_enroll_activate_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
