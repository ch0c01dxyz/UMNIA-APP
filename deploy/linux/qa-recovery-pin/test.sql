-- Run only against a freshly migrated, isolated PostgreSQL cluster on umnia-acc.
-- The bootstrap connection uses a private socket; login connections use TCP/SCRAM.
\set ON_ERROR_STOP on
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_issuance.current_restore) THEN
        RAISE EXCEPTION 'VM PIN test requires an empty disposable database';
    END IF;
END $$;
\set bootstrap_user :USER
\set bootstrap_host :HOST
SELECT gen_random_uuid()::text AS fixture_password, gen_random_uuid()::text AS staff, gen_random_uuid()::text AS restore_case
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption = 'scram-sha-256';
CREATE ROLE umnia_recover_pintest LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_pintest;
CREATE ROLE umnia_issue_pintest LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_grant_issuer TO umnia_issue_pintest;
ALTER ROLE umnia_admin_redeemer LOGIN PASSWORD :'fixture_password';
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role)
    VALUES (:'staff',sha256('pin test staff'),'QA PIN','PLATFORM_OWNER');
CREATE FUNCTION public.pin_test_check(result boolean, test_name text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF result IS DISTINCT FROM true THEN RAISE EXCEPTION 'Check failed: %', test_name; END IF;
END $$;

SELECT public.pin_test_check(
    NOT has_table_privilege('umnia_admin_redeemer','admin_issuance.vm_pin_requests','SELECT')
    AND NOT has_function_privilege('umnia_admin','admin_redemption.vm_pin_request(uuid,bytea)','EXECUTE')
    AND NOT has_function_privilege('umnia_issue_pintest','admin_redemption.vm_pin_redeem(uuid,bytea,bytea,bytea)','EXECUTE')
    AND NOT has_function_privilege('umnia_admin_redeemer','admin_recovery.vm_pin_issue(uuid,uuid,bytea,bytea)','EXECUTE'),
    'private storage and least-privilege transitions');
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.invalidate_after_restore(:'restore_case');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_request(:'restore_case',sha256('old')), 'no approval');
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.approve_restore_grant(:'restore_case',:'staff');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('old')), 'first browser');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_request(:'restore_case',sha256('other')), 'no takeover');
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.approve_restore_grant(:'restore_case',:'staff');
\connect umnia_admin umnia_issue_pintest 127.0.0.1
SELECT public.pin_test_check(admin_recovery.vm_pin_binding(:'restore_case',:'staff') IS NULL, 'reapproval clears pending binding');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('first')), 'new browser after reapproval');
\connect umnia_admin umnia_issue_pintest 127.0.0.1
SELECT public.pin_test_check(admin_recovery.vm_pin_binding(:'restore_case',:'staff') = sha256('first'), 'issuer sees correct binding');
SELECT admin_recovery.vm_pin_issue(:'restore_case',:'staff',sha256('first'),sha256('first verifier'));
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.approve_restore_grant(:'restore_case',:'staff');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('first'),sha256('first verifier'),sha256('session')), 'reapproval revokes issued PIN');
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('second')), 'new request after issue');
\connect umnia_admin umnia_issue_pintest 127.0.0.1
SELECT admin_recovery.vm_pin_issue(:'restore_case',:'staff',sha256('second'),sha256('second verifier'));
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('second')), 'issued request is idempotent');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('first'),sha256('second verifier'),sha256('session')), 'different browser denied');
SELECT public.pin_test_check(admin_redemption.redeem_restore_grant(:'restore_case',sha256('second verifier'),sha256('session')) IS NULL, 'legacy redemption rejects PIN verifier');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('second'),sha256('wrong'),sha256('session')), 'four failed attempts') FROM generate_series(1,4);
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.pin_test_check((SELECT failures = 4 FROM admin_issuance.vm_pin_requests), 'four attempts persisted and foreign browser did not burn one');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('second'),sha256('wrong'),sha256('session')), 'fifth failed attempt');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('second'),sha256('second verifier'),sha256('session')), 'locked after five attempts');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_request(:'restore_case',sha256('third')), 'new browser cannot reset budget');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.pin_test_check((SELECT g.revoked_at IS NOT NULL FROM admin_issuance.vm_pin_requests r
    JOIN admin_auth.enrollment_grants g USING (grant_digest) WHERE r.failures = 5), 'underlying grant revoked');
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.approve_restore_grant(:'restore_case',:'staff');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('third')), 'fresh approval and request');
\connect umnia_admin umnia_issue_pintest 127.0.0.1
SELECT admin_recovery.vm_pin_issue(:'restore_case',:'staff',sha256('third'),sha256('third verifier'));
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.pin_test_check((SELECT r.expires_at = g.issued_at + interval '10 minutes'
    FROM admin_issuance.vm_pin_requests r JOIN admin_auth.enrollment_grants g USING (grant_digest)), '10-minute issuance lifetime');
UPDATE admin_issuance.vm_pin_requests SET expires_at = clock_timestamp() - interval '1 second';
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('third'),sha256('third verifier'),sha256('session')), 'expires');
\connect umnia_admin umnia_recover_pintest 127.0.0.1
SELECT admin_recovery.approve_restore_grant(:'restore_case',:'staff');
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(admin_redemption.vm_pin_request(:'restore_case',sha256('fourth')), 'last browser');
\connect umnia_admin umnia_issue_pintest 127.0.0.1
SELECT admin_recovery.vm_pin_issue(:'restore_case',:'staff',sha256('fourth'),sha256('fourth verifier'));
\connect umnia_admin umnia_admin_redeemer 127.0.0.1
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(gen_random_uuid(),sha256('fourth'),sha256('fourth verifier'),sha256('session')), 'different case denied');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('fourth'),sha256('wrong'),sha256('session')), 'four misses before success') FROM generate_series(1,4);
SELECT public.pin_test_check(admin_redemption.vm_pin_redeem(:'restore_case',sha256('fourth'),sha256('fourth verifier'),sha256('session')), 'correct code');
SELECT public.pin_test_check(NOT admin_redemption.vm_pin_redeem(:'restore_case',sha256('fourth'),sha256('fourth verifier'),sha256('second session')), 'single use');
SELECT public.pin_test_check(admin_redemption.recovery_principal(:'restore_case',sha256('session')) = :'staff', 'session bound to approved case and principal');
\echo VM_PIN_SQL_PASS
