-- Disposable bootstrap fixture. No plaintext grant material enters PostgreSQL.
BEGIN ISOLATION LEVEL READ COMMITTED;
CREATE ROLE umnia_recover_approver LOGIN;
CREATE ROLE umnia_issue_console LOGIN;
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
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_recover_approver;
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
SELECT public.fixture_issue_denied(:first,:staff2,'Fresh recovery approval required');
SELECT admin_recovery.issue_restore_grant(:first,:staff1,sha256('fixture-one'));
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
RESET SESSION AUTHORIZATION;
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
SET SESSION AUTHORIZATION umnia_recover_approver;
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
RESET SESSION AUTHORIZATION;
DO $$
BEGIN
    IF EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE revoked_at IS NULL)
    THEN RAISE EXCEPTION 'Replacement approval left the previous grant usable'; END IF;
END $$;
UPDATE admin_issuance.approvals SET expires_at=clock_timestamp()-interval '1 second';
SET SESSION AUTHORIZATION umnia_issue_console;
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_recover_approver;
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
SELECT admin_recovery.invalidate_after_restore(:second);
SELECT admin_recovery.invalidate_after_restore(:first);
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
SELECT public.fixture_issue_denied(:first,:staff1,'No current restore for this disabled principal');
SELECT public.fixture_issue_denied(:second,:staff1,'Fresh recovery approval required');
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_recover_approver;
SELECT admin_recovery.approve_restore_grant(:second,:staff1);
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
SELECT admin_recovery.issue_restore_grant(:second,:staff1,sha256('fixture-two'));
RESET SESSION AUTHORIZATION;
ROLLBACK;
