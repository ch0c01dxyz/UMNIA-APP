-- Disposable Admin database fixture. issuer_host must negotiate SCRAM.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''8d407a17-6b77-440f-be6c-eb7027fd4d17'''
\set restore_case '''cb87b678-ae59-45e5-b1f1-b776441e2305'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_initial_redeemer' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Initial redemption test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_initial_redeemer LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_redeem_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_redeem_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_redeem_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_grant_issuer TO umnia_issue_redeem_ci;
GRANT umnia_admin_recovery TO umnia_recover_redeem_ci;
GRANT umnia_admin_enrollment TO umnia_enroll_redeem_ci;
CREATE FUNCTION public.initial_redeem_assert(ok boolean, message text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%', message; END IF;
END $$;
SELECT public.initial_redeem_assert(NOT EXISTS (
    SELECT FROM (VALUES ('umnia_admin'),('umnia_admin_redeemer'),('umnia_admin_grant_issuer'),('umnia_admin_enrollment'),
        ('umnia_admin_recovery')) v(role_name)
    WHERE has_function_privilege(role_name,'admin_initial.redeem_initial_grant(bytea,bytea)','EXECUTE')
       OR has_function_privilege(role_name,'admin_initial.enrollment_principal(bytea)','EXECUTE'))
    AND NOT has_schema_privilege('umnia_admin_initial_redeemer','admin_auth','USAGE')
    AND NOT has_schema_privilege('umnia_admin_initial_redeemer','admin_redemption','USAGE')
    AND NOT has_table_privilege('umnia_admin_initial_redeemer','admin_initial.redemptions','SELECT')
    AND NOT has_function_privilege('umnia_admin_initial_redeemer','admin_initial.eligible(uuid)','EXECUTE'),
    'Initial redemption crossed role boundary');
SET SESSION AUTHORIZATION umnia_admin_initial_redeemer;
DO $$ BEGIN
    BEGIN PERFORM admin_initial.enrollment_principal(NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN; END;
    RAISE EXCEPTION 'Initial redeemer accepted impersonation';
END $$;
RESET SESSION AUTHORIZATION;
\connect umnia_admin umnia_enroll_redeem_ci :issuer_host
SELECT admin_provision.register_pending(:staff,'Initial redeem',sha256('initial redeem fixture'),'fixture case');
\connect umnia_admin umnia_issue_redeem_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('early'));
SELECT admin_recovery.issue_initial_grant(:staff,sha256('race grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.redeem_initial_grant(sha256('early'),sha256('one')) IS NULL
    AND admin_initial.redeem_initial_grant(sha256('race grant'),sha256('race grant')) IS NULL
    AND admin_initial.redeem_initial_grant(sha256('race grant'),'x'::bytea) IS NULL,'Revoked grant or invalid bearer accepted');
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_initial_redeemer
\setenv PGDATABASE umnia_admin
\! set -eu; race() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT admin_initial.redeem_initial_grant(sha256('race grant'),sha256('$1')); SELECT pg_sleep(0.2); COMMIT"; }; race a & pid=$!; race b && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Redemption race failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT public.initial_redeem_assert((SELECT count(*)=1 FROM (VALUES (sha256('a')), (sha256('b'))) v(digest)
    WHERE admin_initial.enrollment_principal(digest)=:staff)
    AND admin_initial.redeem_initial_grant(sha256('race grant'),sha256('replay')) IS NULL,'Race or replay accepted');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.initial_redeem_assert((SELECT count(*)=1 FROM admin_initial.redemptions r
    JOIN admin_auth.enrollment_grants g USING(grant_digest) WHERE r.expires_at-g.consumed_at=interval '10 minutes')
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='initial_grant_redeemed' AND target_principal_id=:staff)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions) AND NOT EXISTS (SELECT FROM admin_redemption.bindings),
    'Incorrect receipt, deadline, audit or normal/recovery session');
\connect umnia_admin umnia_issue_redeem_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('replacement'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.enrollment_principal(sha256('a')) IS NULL
    AND admin_initial.enrollment_principal(sha256('b')) IS NULL,'Old bearer survived reissue');
SELECT public.initial_redeem_assert(admin_initial.redeem_initial_grant(sha256('replacement'),sha256('fresh'))=:staff,
    'Replacement after lost response failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_initial.redemptions SET expires_at=clock_timestamp() WHERE session_digest=sha256('fresh');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.enrollment_principal(sha256('fresh')) IS NULL,'Expired bearer accepted');
\connect umnia_admin umnia_issue_redeem_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('expiring'));
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.enrollment_grants SET issued_at=now()-interval '11 minutes',expires_at=now()-interval '1 minute'
    WHERE grant_digest=sha256('expiring');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.redeem_initial_grant(sha256('expiring'),sha256('late')) IS NULL,'Expired grant accepted');
\connect umnia_admin umnia_issue_redeem_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('before restore'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.redeem_initial_grant(sha256('before restore'),sha256('last'))=:staff,
    'Valid grant rejected before restore');
\connect umnia_admin umnia_recover_redeem_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
SELECT admin_recovery.approve_restore_grant(:restore_case,:staff);
\connect umnia_admin umnia_issue_redeem_ci :issuer_host
SELECT admin_recovery.issue_restore_grant(:restore_case,:staff,sha256('recovery only'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_redeem_assert(admin_initial.enrollment_principal(sha256('last')) IS NULL
    AND admin_initial.redeem_initial_grant(sha256('recovery only'),sha256('wrong purpose')) IS NULL,
    'Restore left an initial bearer valid or initial path accepted a recovery grant');
\connect umnia_admin :bootstrap_user :bootstrap_host
ALTER ROLE umnia_admin_initial_redeemer NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.initial_redeem_assert(boolean,text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE target_principal_id=:staff OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id=:staff;
DROP ROLE umnia_issue_redeem_ci, umnia_recover_redeem_ci, umnia_enroll_redeem_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
