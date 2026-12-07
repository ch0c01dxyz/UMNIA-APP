-- Disposable Admin database. Fixtures sign in through the normal SCRAM role.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''4617470f-0fa3-44c4-9dd1-3ae4acdd3c94'''
\set other '''b0da167e-4437-4a25-9bab-f55ce12ad5d0'''
\set restore_case '''8bbf6c9d-ac64-4db4-98b6-389e71bdc8ab'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.sessions) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Single-key loss test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_loss_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_loss_ci;
CREATE FUNCTION public.loss_assert(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
SELECT public.loss_assert(NOT EXISTS (SELECT FROM (VALUES ('umnia_admin'),('umnia_admin_recovery'),
    ('umnia_admin_grant_issuer'),('umnia_admin_enrollment'),('umnia_admin_initial_redeemer'),('umnia_admin_redeemer'),
    ('umnia_admin_signin'),('umnia_recover_loss_ci')) v(role_name)
    WHERE has_function_privilege(role_name,'admin_auth.revoke_lost_key(uuid,bigint,bytea,bytea)','EXECUTE')),
    'Private operation was granted to a caller');
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status) VALUES
    (:staff,sha256('loss handle'),'Loss fixture','PLATFORM_OWNER','active'),(:other,sha256('other handle'),'Other','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at) VALUES
    (sha256('survivor id'),:staff,sha256('survivor key'),now()),(sha256('lost id'),:staff,sha256('lost key'),now()),
    (sha256('other id'),:other,sha256('other key'),now()),(sha256('other spare'),:other,sha256('other spare key'),now());
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at,revoked_at) VALUES
    (sha256('old id'),:staff,sha256('old key'),now()-interval '1 hour','2020-01-01 UTC');
CREATE FUNCTION public.loss_signin(label text,id bytea,cose bytea,handle bytea,version bigint) RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    origin constant text := 'https://rootumnia.localhost:8443';
    challenge bytea := sha256(convert_to(label||' challenge','UTF8'));
    browser bytea := sha256(convert_to(label||' browser','UTF8'));
BEGIN
    IF NOT admin_signin.begin_login(challenge,browser,origin) THEN RETURN false; END IF;
    RETURN admin_signin.finish_login(challenge,browser,origin,id,handle,cose,version,0,
        sha256(convert_to(label,'UTF8')),sha256(convert_to(label||' csrf','UTF8')),NULL);
END $$;
\connect umnia_admin umnia_admin_signin :issuer_host
DO $$ BEGIN
    BEGIN PERFORM admin_auth.revoke_lost_key(NULL,NULL,NULL,NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN; END;
    RAISE EXCEPTION 'Listener invoked private revocation';
END $$;
SELECT public.loss_assert(public.loss_signin('survivor session',sha256('survivor id'),sha256('survivor key'),sha256('loss handle'),1)
    AND public.loss_signin('lost session',sha256('lost id'),sha256('lost key'),sha256('loss handle'),1)
    AND public.loss_signin('other session',sha256('other id'),sha256('other key'),sha256('other handle'),1),
    'Could not establish real sign-in sessions');
\connect umnia_admin :bootstrap_user :bootstrap_host
SET ROLE umnia_admin_migrator;
SELECT public.loss_assert(NOT admin_auth.revoke_lost_key(:staff,1,sha256('lost id'),sha256('lost id'))
    AND NOT admin_auth.revoke_lost_key(:staff,2,sha256('survivor id'),sha256('lost id'))
    AND NOT admin_auth.revoke_lost_key(:staff,1,sha256('survivor id'),sha256('other id'))
    AND NOT admin_auth.revoke_lost_key(:staff,1,sha256('survivor id'),sha256('old id')),
    'Accepted identical, stale, foreign or historical credential');
BEGIN;
UPDATE admin_auth.credentials SET verified_at=NULL WHERE credential_id=sha256('survivor id');
SELECT public.loss_assert(NOT admin_auth.revoke_lost_key(:staff,1,sha256('survivor id'),sha256('lost id')),'Unverified survivor accepted');
ROLLBACK;
BEGIN;
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES (sha256('extra id'),:staff,sha256('extra key'),now());
SELECT public.loss_assert(NOT admin_auth.revoke_lost_key(:staff,1,sha256('survivor id'),sha256('lost id')),'Extra live key accepted');
ROLLBACK;
BEGIN;
SELECT public.loss_assert(admin_auth.revoke_lost_key(:staff,1,sha256('survivor id'),sha256('lost id')),'Exact pair was rejected');
ROLLBACK;
SELECT public.loss_assert((SELECT count(*)=3 FROM admin_auth.sessions WHERE revoked_at IS NULL)
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE action='admin_lost_key_revoked')
    AND (SELECT revoked_at IS NULL FROM admin_auth.credentials WHERE credential_id=sha256('lost id'))
    AND (SELECT authorization_version=1 FROM admin_auth.principals WHERE id=:staff),'Rolled-back revocation changed access');
RESET ROLE;
\setenv PGHOST :bootstrap_host
\setenv PGUSER :bootstrap_user
\setenv PGDATABASE umnia_admin
\! set -eu; revoke() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SET LOCAL ROLE umnia_admin_migrator; SELECT admin_auth.revoke_lost_key('4617470f-0fa3-44c4-9dd1-3ae4acdd3c94',1,sha256('survivor id'),sha256('lost id')); SELECT pg_sleep(0.2); COMMIT;"; }; revoke & pid=$!; revoke && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent private revocation failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT public.loss_assert((SELECT status='active' AND authorization_version=2 FROM admin_auth.principals WHERE id=:staff)
    AND (SELECT revoked_at IS NULL FROM admin_auth.credentials WHERE credential_id=sha256('survivor id'))
    AND (SELECT revoked_at IS NOT NULL FROM admin_auth.credentials WHERE credential_id=sha256('lost id'))
    AND (SELECT revoked_at='2020-01-01 UTC'::timestamptz FROM admin_auth.credentials WHERE credential_id=sha256('old id'))
    AND (SELECT count(*)=2 FROM admin_auth.sessions WHERE principal_id=:staff AND revoked_at IS NOT NULL)
    AND (SELECT count(*)=1 FROM admin_auth.audit_events e JOIN admin_auth.credentials c ON e.recorded_at=c.revoked_at
        WHERE c.credential_id=sha256('lost id') AND e.action='admin_lost_key_revoked' AND e.outcome='success'
          AND e.operator_identity=session_user AND e.target_principal_id=:staff)
    AND NOT admin_auth.revoke_lost_key(:staff,2,sha256('survivor id'),sha256('lost id')),
    'Concurrent single-key revocation corrupted authority, history or audit');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.loss_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('survivor session')))
    AND NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('lost session')))
    AND EXISTS (SELECT FROM admin_signin.whoami(sha256('other session')))
    AND NOT public.loss_signin('lost retry',sha256('lost id'),sha256('lost key'),sha256('loss handle'),2)
    AND public.loss_signin('survivor retry',sha256('survivor id'),sha256('survivor key'),sha256('loss handle'),2),
    'Old session, lost key, surviving key or unaffected account has incorrect access');
\connect umnia_admin umnia_recover_loss_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin :bootstrap_user :bootstrap_host
SET ROLE umnia_admin_migrator;
SELECT public.loss_assert(NOT admin_auth.revoke_lost_key(:other,2,sha256('other id'),sha256('other spare')),'Disabled restored principal accepted');
RESET ROLE;
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.loss_assert(boolean,text), public.loss_signin(text,bytea,bytea,bytea,bigint);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.sessions WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.credentials WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.challenges WHERE purpose='login';
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:staff,:other) OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_recover_loss_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
