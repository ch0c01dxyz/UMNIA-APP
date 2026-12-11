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
ALTER ROLE umnia_admin_redeemer LOGIN PASSWORD :'fixture_password';
ALTER ROLE umnia_admin_initial_redeemer LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_password_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_password_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_password_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_enrollment TO umnia_enroll_password_ci;
GRANT umnia_admin_grant_issuer TO umnia_issue_password_ci;
GRANT umnia_admin_recovery TO umnia_recover_password_ci;
CREATE FUNCTION public.password_setup_assert(ok boolean,message text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',message; END IF;
END $$;

\set encoded '$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'
\connect umnia_admin umnia_enroll_password_ci :issuer_host
SELECT admin_provision.register_pending_u2f(:staff,'Single key',sha256('fixture user handle'),'fixture case','fixture.admin');
\connect umnia_admin umnia_issue_password_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('initial grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT admin_initial.redeem_initial_grant(sha256('initial grant'),:bearer);
SELECT public.password_setup_assert(admin_initial.password_profile(:bearer),'Wrong initial profile');
SELECT public.password_setup_assert(NOT admin_initial.activate_password_key(:bearer,:'encoded'),'Activated before proof');
SELECT * FROM admin_initial.begin_registration(:bearer,sha256('registration'));
SELECT public.password_setup_assert(admin_initial.finish_registration(:bearer,sha256('registration'),sha256('key id'),sha256('public key'),0),'Registration failed');
SELECT * FROM admin_initial.begin_registration(:bearer,sha256('extra registration'));
SELECT public.password_setup_assert(NOT admin_initial.finish_registration(:bearer,sha256('extra registration'),sha256('extra id'),sha256('extra key'),0),'Extra key registered');
SELECT public.password_setup_assert(admin_initial.begin_proof(:bearer,sha256('proof'))=sha256('key id'),'Unexpected proof target');
SELECT public.password_setup_assert(admin_initial.finish_proof(:bearer,sha256('proof'),sha256('key id'),1),'Proof failed');
SELECT public.password_setup_assert(NOT admin_initial.activate_enrollment(:bearer),'Dual-key fallback activated single key');
SELECT public.password_setup_assert(admin_initial.activate_password_key(:bearer,:'encoded'),'Activation failed');
SELECT public.password_setup_assert(NOT admin_initial.activate_password_key(:bearer,:'encoded'),'Consumed session changed password');
\connect umnia_admin umnia_recover_password_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
SELECT admin_recovery.approve_restore_grant(:restore_case,:staff);
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.password_setup_assert((SELECT password_hash IS NULL AND credential_id IS NULL AND account_name='fixture.admin' FROM admin_signin.password_profiles WHERE principal_id=:staff),'Credential survived restore');
\connect umnia_admin umnia_issue_password_ci :issuer_host
SELECT admin_recovery.issue_restore_grant(:restore_case,:staff,sha256('new grant'));
\connect umnia_admin umnia_admin_redeemer :issuer_host
\set fresh 'sha256(''fresh bearer'')'
SELECT admin_redemption.redeem_restore_grant(:restore_case,sha256('new grant'),:fresh);
SELECT public.password_setup_assert(admin_redemption.password_profile(:restore_case,:fresh),'Wrong restore profile');
SELECT admin_redemption.begin_registration(:restore_case,:fresh,sha256('new registration'));
SELECT public.password_setup_assert(admin_redemption.finish_registration(:restore_case,:fresh,sha256('new registration'),sha256('new id'),sha256('new public key'),0),'Restore registration failed');
SELECT public.password_setup_assert(NOT admin_redemption.set_password_key(:restore_case,:fresh,:'encoded'),'Unproven credential bound');
SELECT admin_redemption.begin_proof(:restore_case,:fresh,sha256('new proof'));
SELECT public.password_setup_assert(admin_redemption.finish_proof(:restore_case,:fresh,sha256('new proof'),sha256('new id'),1),'Restore proof failed');
\connect umnia_admin umnia_recover_password_ci :issuer_host
SELECT public.password_setup_assert(NOT admin_recovery.activate_restored_principal(:restore_case,:staff),'Activated without password');
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT public.password_setup_assert(admin_redemption.set_password_key(:restore_case,:fresh,:'encoded'),'Restore password binding failed');
SELECT public.password_setup_assert(NOT admin_redemption.set_password_key(:restore_case,:fresh,:'encoded'),'Replay replaced verifier');
\connect umnia_admin umnia_recover_password_ci :issuer_host
SELECT public.password_setup_assert(admin_recovery.activate_restored_principal(:restore_case,:staff),'Console activation failed');
\connect umnia_admin umnia_issue_password_ci :issuer_host
SELECT public.password_setup_assert(admin_recovery.ready_to_reopen(:restore_case,:staff),'Reopening failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
ALTER ROLE umnia_admin_initial_redeemer NOLOGIN PASSWORD NULL;
ALTER ROLE umnia_admin_redeemer NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.password_setup_assert(boolean,text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_signin.password_profiles WHERE principal_id=:staff;
DELETE FROM admin_auth.credentials WHERE principal_id=:staff;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:staff,:other) OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_issue_password_ci, umnia_recover_password_ci, umnia_enroll_password_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
