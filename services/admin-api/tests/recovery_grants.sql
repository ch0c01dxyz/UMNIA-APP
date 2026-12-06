-- Disposable empty CI instance only. Issuer checks use a real SCRAM-authenticated connection.
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.audit_events) OR EXISTS (SELECT FROM admin_issuance.current_restore)
    THEN RAISE EXCEPTION 'Grant test requires an empty disposable Admin instance'; END IF;
END $$;
\set bootstrap_user :USER
\set bootstrap_host :HOST
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption = 'scram-sha-256';
CREATE ROLE umnia_recover_approver LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_console LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_approver;
GRANT umnia_admin_grant_issuer TO umnia_issue_console;
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role)
VALUES ('00000000-0000-4000-8000-000000000001',sha256('staff1'),'Staff one','PLATFORM_OWNER'),
       ('00000000-0000-4000-8000-000000000002',sha256('staff2'),'Staff two','PLATFORM_OWNER');
CREATE FUNCTION public.fixture_issue_denied(c uuid, p uuid, msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    BEGIN
        PERFORM admin_recovery.issue_restore_grant(c,p,sha256('fixture-denied'));
    EXCEPTION WHEN raise_exception THEN
        IF SQLERRM = msg THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Unexpected grant issuance';
END $$;
\set first '''9e08733d-4b71-49c1-ae40-6e28320fb138'''
\set second '''f98d8efc-1ed0-43fd-a104-493454a14702'''
\set staff1 '''00000000-0000-4000-8000-000000000001'''
\set staff2 '''00000000-0000-4000-8000-000000000002'''
DO $$
BEGIN
    IF has_function_privilege('umnia_recover_approver','admin_recovery.issue_restore_grant(uuid,uuid,bytea)','EXECUTE')
       OR has_function_privilege('umnia_issue_console','admin_recovery.approve_restore_grant(uuid,uuid)','EXECUTE')
       OR has_function_privilege('umnia_admin','admin_recovery.issue_restore_grant(uuid,uuid,bytea)','EXECUTE')
       OR has_function_privilege('umnia_admin_enrollment','admin_recovery.issue_restore_grant(uuid,uuid,bytea)','EXECUTE')
       OR has_schema_privilege('umnia_issue_console','admin_auth','USAGE')
       OR has_schema_privilege('umnia_recover_approver','admin_issuance','USAGE')
       OR has_schema_privilege('umnia_issue_console','admin_issuance','USAGE')
    THEN RAISE EXCEPTION 'Unexpected recovery issuance privileges'; END IF;
END $$;
SET SESSION AUTHORIZATION umnia_recover_approver;
SELECT admin_recovery.invalidate_after_restore(:first);
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.approve_restore_grant('9e08733d-4b71-49c1-ae40-6e28320fb138',
                                                    '00000000-0000-4000-8000-000000000001');
    EXCEPTION WHEN insufficient_privilege THEN
        IF SQLERRM='Authenticated recovery operator connection required' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Accepted an unauthenticated or impersonated approver';
END $$;
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.issue_restore_grant('9e08733d-4b71-49c1-ae40-6e28320fb138',
                              '00000000-0000-4000-8000-000000000001', sha256('fixture-trust'));
    EXCEPTION WHEN insufficient_privilege THEN
        IF SQLERRM='Authenticated issuer connection required' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Accepted an unauthenticated or impersonated issuer';
END $$;
RESET SESSION AUTHORIZATION;
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff2,'Fresh recovery approval required');
SELECT admin_recovery.issue_restore_grant(:first,:staff1,sha256('fixture-one'));
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE grant_digest = sha256('fixture-one')
                   AND purpose='recover' AND revoked_at IS NULL AND expires_at-issued_at=interval '10 minutes')
       OR EXISTS (SELECT FROM admin_auth.principals WHERE status<>'disabled')
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_grant_approved'
           AND operator_identity='umnia_recover_approver')<>1
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_grant_issued'
           AND operator_identity='umnia_issue_console')<>1
    THEN RAISE EXCEPTION 'Incorrect grant, audit or principal state'; END IF;
END $$;
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$
BEGIN
    IF EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE revoked_at IS NULL)
    THEN RAISE EXCEPTION 'Replacement approval left the previous grant usable'; END IF;
END $$;
UPDATE admin_issuance.approvals SET expires_at=clock_timestamp()-interval '1 second';
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
SELECT admin_recovery.invalidate_after_restore(:second);
SELECT admin_recovery.invalidate_after_restore(:first);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'No current restore for this disabled principal');
SELECT public.fixture_issue_denied(:second,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:second,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT admin_recovery.issue_restore_grant(:second,:staff1,sha256('fixture-two'));
\connect umnia_admin :bootstrap_user :bootstrap_host
BEGIN;
DROP FUNCTION public.fixture_issue_denied(uuid,uuid,text);
DELETE FROM admin_auth.audit_events WHERE correlation_id IN (:first,:second);
DELETE FROM admin_auth.enrollment_grants WHERE principal_id IN (:staff1,:staff2);
DELETE FROM admin_issuance.current_restore WHERE case_id=:second;
DELETE FROM admin_auth.principals WHERE id IN (:staff1,:staff2);
DROP ROLE umnia_issue_console, umnia_recover_approver;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
