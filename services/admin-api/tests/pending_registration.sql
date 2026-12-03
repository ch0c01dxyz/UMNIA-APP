-- Disposable bootstrap test. Test roles and records are rolled back together.
BEGIN;
CREATE ROLE umnia_enroll_fixture LOGIN;
CREATE ROLE ci_admin_recovery NOLOGIN;
GRANT umnia_admin_enrollment TO umnia_enroll_fixture;
SET SESSION AUTHORIZATION umnia_enroll_fixture;
SELECT admin_provision.register_pending('12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86','Fixture',decode(repeat('11',32),'hex'),'fixture case');
SELECT admin_provision.register_pending('12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86','Fixture',decode(repeat('22',32),'hex'),'fixture retry');
RESET SESSION AUTHORIZATION;
DO $check$
BEGIN
  IF (SELECT count(*) FROM admin_auth.audit_events WHERE target_principal_id='12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86' AND operator_identity='umnia_enroll_fixture') <> 1
     OR NOT EXISTS (SELECT FROM admin_auth.principals WHERE id='12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86' AND status='pending' AND user_handle=decode(repeat('11',32),'hex'))
     OR EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE principal_id='12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86') THEN
    RAISE EXCEPTION 'Registration retry changed identity, audit or grant state';
  END IF;
  IF has_function_privilege('umnia_admin','admin_provision.register_pending(uuid,text,bytea,text)','EXECUTE')
     OR has_function_privilege('ci_admin_recovery','admin_provision.register_pending(uuid,text,bytea,text)','EXECUTE')
     OR has_schema_privilege('umnia_enroll_fixture','admin_auth','USAGE') THEN
    RAISE EXCEPTION 'Unexpected enrollment privilege';
  END IF;
END;
$check$;
UPDATE admin_auth.principals SET status='disabled' WHERE id='12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86';
SET SESSION AUTHORIZATION umnia_enroll_fixture;
DO $check$
BEGIN
  BEGIN
    PERFORM admin_provision.register_pending('12dd4ffa-6c5b-4b90-82b9-ae62c5d82d86','Fixture',decode(repeat('33',32),'hex'),'retry');
  EXCEPTION WHEN raise_exception THEN
    IF SQLERRM = 'Initial enrollment unavailable for this principal' THEN RETURN; END IF;
    RAISE;
  END;
  RAISE EXCEPTION 'Registration accepted a disabled principal';
END;
$check$;
RESET SESSION AUTHORIZATION;
ROLLBACK;
