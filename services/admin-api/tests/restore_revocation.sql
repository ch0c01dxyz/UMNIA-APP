-- Disposable database only. The fixtures and all revocations roll back.
BEGIN ISOLATION LEVEL REPEATABLE READ;
CREATE ROLE umnia_recover_fixture LOGIN;
GRANT umnia_admin_recovery TO umnia_recover_fixture;
SET SESSION AUTHORIZATION umnia_recover_fixture;
DO $$
BEGIN
    BEGIN
        PERFORM admin_recovery.invalidate_after_restore(gen_random_uuid());
    EXCEPTION WHEN raise_exception THEN
        IF SQLERRM = 'Restore invalidation requires READ COMMITTED isolation' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Restore accepted stale snapshot isolation';
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK;
BEGIN ISOLATION LEVEL READ COMMITTED;
CREATE ROLE umnia_recover_fixture LOGIN;
GRANT umnia_admin_recovery TO umnia_recover_fixture;
INSERT INTO admin_auth.principals(user_handle,display_label,platform_role,status)
SELECT sha256(convert_to(s,'UTF8')),s,'PLATFORM_OWNER',s FROM unnest(ARRAY['active','pending','disabled']) s;
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose)
SELECT decode(k,'hex'),id,decode('01','hex') FROM admin_auth.principals CROSS JOIN unnest(ARRAY['11','22']) k WHERE status='active';
INSERT INTO admin_auth.sessions(session_digest,principal_id,authorization_version,idle_expires_at,expires_at)
SELECT user_handle,id,1,now()+interval '5 minutes',now()+interval '10 minutes' FROM admin_auth.principals;
INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
SELECT user_handle,id,'enroll',now()+interval '10 minutes' FROM admin_auth.principals;
INSERT INTO admin_auth.challenges(challenge_digest,browser_binding_digest,purpose,expected_origin,expires_at)
VALUES (sha256('challenge'),sha256('browser'),'login','https://localhost',now()+interval '10 minutes');
DO $$
BEGIN
    IF has_function_privilege('umnia_admin','admin_recovery.invalidate_after_restore(uuid)','EXECUTE')
       OR has_function_privilege('umnia_admin_enrollment','admin_recovery.invalidate_after_restore(uuid)','EXECUTE')
       OR has_schema_privilege('umnia_recover_fixture','admin_auth','USAGE') THEN
        RAISE EXCEPTION 'Unexpected recovery privileges';
    END IF;
END $$;
SET SESSION AUTHORIZATION umnia_recover_fixture;
SELECT admin_recovery.invalidate_after_restore('197370c9-6a51-4ceb-8366-ed6a45582df2');
SELECT admin_recovery.invalidate_after_restore('197370c9-6a51-4ceb-8366-ed6a45582df2');
RESET SESSION AUTHORIZATION;
DO $$
BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals WHERE status <> 'disabled' OR authorization_version <> 2)
       OR EXISTS (SELECT FROM admin_auth.sessions WHERE revoked_at IS NULL)
       OR EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE revoked_at IS NULL)
       OR EXISTS (SELECT FROM admin_auth.credentials WHERE revoked_at IS NULL)
       OR EXISTS (SELECT FROM admin_auth.challenges WHERE consumed_at IS NULL)
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_access_invalidated'
           AND operator_identity='umnia_recover_fixture' AND correlation_id='197370c9-6a51-4ceb-8366-ed6a45582df2') <> 1
    THEN RAISE EXCEPTION 'Incomplete or non-idempotent restore invalidation'; END IF;
END $$;
-- A delayed retry must leave subsequent enrollment intact. A new restore must revoke it.
UPDATE admin_auth.principals SET status='active' WHERE display_label='active';
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose)
SELECT decode('33','hex'),id,decode('01','hex') FROM admin_auth.principals WHERE status='active';
SET SESSION AUTHORIZATION umnia_recover_fixture;
SELECT admin_recovery.invalidate_after_restore('197370c9-6a51-4ceb-8366-ed6a45582df2');
RESET SESSION AUTHORIZATION;
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM admin_auth.principals WHERE status='active' AND authorization_version=2)
       OR NOT EXISTS (SELECT FROM admin_auth.credentials WHERE credential_id=decode('33','hex') AND revoked_at IS NULL)
    THEN RAISE EXCEPTION 'A delayed retry revoked replacement access'; END IF;
END $$;
SET SESSION AUTHORIZATION umnia_recover_fixture;
SELECT admin_recovery.invalidate_after_restore('376ecc9d-70e1-43f2-8db9-0c351836121b');
RESET SESSION AUTHORIZATION;
DO $$
BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals WHERE status <> 'disabled' OR authorization_version <> 3)
       OR EXISTS (SELECT FROM admin_auth.credentials WHERE revoked_at IS NULL)
    THEN RAISE EXCEPTION 'A new restore left replacement access valid'; END IF;
END $$;
ROLLBACK;
