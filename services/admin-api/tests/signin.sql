-- Disposable Admin database. The named sign-in role must use genuine SCRAM.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''c3e96136-8726-4396-8450-6c49ea895fb2'''
\set restore_case '''a0bb2ab6-501a-4868-b715-f20a8bb7c40a'''
\set origin '''https://rootumnia.localhost:8443'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.sessions) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Sign-in test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_signin_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_signin_ci;
CREATE FUNCTION public.signin_assert(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
CREATE FUNCTION public.options(c text,b text) RETURNS boolean LANGUAGE sql AS $$
    SELECT admin_signin.begin_login(sha256(convert_to(c,'UTF8')),sha256(convert_to(b,'UTF8')),'https://rootumnia.localhost:8443')
$$;
CREATE FUNCTION public.finish(c text,b text,token text,counter bigint,version bigint DEFAULT 1,old_token text DEFAULT NULL)
RETURNS boolean LANGUAGE sql AS $$
    SELECT admin_signin.finish_login(sha256(convert_to(c,'UTF8')),sha256(convert_to(b,'UTF8')),'https://rootumnia.localhost:8443',
        sha256('primary id'),sha256('staff handle'),sha256('primary key'),version,counter,sha256(convert_to(token,'UTF8')),
        sha256(convert_to(token||' csrf','UTF8')),sha256(convert_to(old_token,'UTF8')))
$$;
SELECT public.signin_assert(NOT EXISTS (SELECT FROM (VALUES ('umnia_admin'),('umnia_admin_redeemer'),
    ('umnia_admin_initial_redeemer'),('umnia_admin_grant_issuer'),('umnia_admin_enrollment'),('umnia_admin_recovery')) v(role_name)
    WHERE has_function_privilege(role_name,'admin_signin.whoami(bytea)','EXECUTE'))
    AND NOT has_schema_privilege('umnia_admin_signin','admin_initial','USAGE')
    AND NOT has_schema_privilege('umnia_admin_signin','admin_redemption','USAGE')
    AND NOT has_table_privilege('umnia_admin_signin','admin_auth.credentials','SELECT')
    AND NOT has_function_privilege('umnia_admin_signin','admin_signin.consume_challenge(bytea,bytea,text)','EXECUTE'),
    'Unexpected sign-in authority');
SET SESSION AUTHORIZATION umnia_admin_signin;
DO $$ BEGIN
    BEGIN PERFORM admin_signin.whoami(NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN; END;
    RAISE EXCEPTION 'Sign-in accepted impersonated runtime';
END $$;
RESET SESSION AUTHORIZATION;
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status)
    VALUES (:staff,sha256('staff handle'),'Platform Staff','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES (sha256('primary id'),:staff,sha256('primary key'),clock_timestamp()),
           (sha256('spare id'),:staff,sha256('spare key'),clock_timestamp());
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT admin_signin.begin_login(sha256('c'),sha256('b'),'https://example.invalid'),'Foreign origin accepted');
SELECT public.signin_assert(public.options('stale','one') AND public.options('c1','one'),'Options failed');
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.login_key(sha256('stale'),sha256('one'),:origin,sha256('primary id'),sha256('staff handle')))
    AND NOT EXISTS (SELECT FROM admin_signin.login_key(sha256('c1'),sha256('other'),:origin,sha256('primary id'),sha256('staff handle')))
    AND NOT EXISTS (SELECT FROM admin_signin.login_key(sha256('c1'),sha256('one'),:origin,sha256('primary id'),sha256('other handle')))
    AND EXISTS (SELECT FROM admin_signin.login_key(sha256('c1'),sha256('one'),:origin,sha256('primary id'),sha256('staff handle'))
        WHERE public_key_cose=sha256('primary key') AND authorization_version=1), 'Challenge, browser or handle binding incorrect');
SELECT public.signin_assert(NOT admin_signin.finish_login(sha256('c1'),sha256('one'),:origin,sha256('primary id'),sha256('staff handle'),
    sha256('wrong key'),1,1,sha256('s1'),sha256('s1 csrf'),NULL),'Different verification key accepted');
SELECT public.signin_assert(NOT public.finish('c1','one','s1',1),'Consumed failed challenge replayed');
SELECT public.options('fail','failure cookie');
SELECT admin_signin.fail_login(sha256('fail'),sha256('failure cookie'),:origin);
SELECT admin_signin.fail_login(sha256('fail'),sha256('failure cookie'),:origin);
SELECT public.signin_assert(NOT public.finish('fail','failure cookie','s1',1),'Failed verification left live challenge');
SELECT public.options('before version','version cookie');
SELECT * FROM admin_signin.login_key(sha256('before version'),sha256('version cookie'),:origin,sha256('primary id'),sha256('staff handle'));
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET authorization_version=2 WHERE id=:staff;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT public.finish('before version','version cookie','s1',1),'Stale authorization version accepted');
SELECT public.options('expired challenge','expiry cookie');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.challenges SET issued_at=now()-interval '6 minutes',expires_at=now()-interval '1 minute' WHERE challenge_digest=sha256('expired challenge');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT public.finish('expired challenge','expiry cookie','s1',1,2),'Expired challenge accepted');
SELECT public.options('race','race cookie');
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_signin
\setenv PGDATABASE umnia_admin
\! set -eu; finish() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT public.finish('race','race cookie','racing session',2,2); SELECT pg_sleep(0.2); COMMIT;"; }; finish & pid=$!; finish && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent sign-in failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.signin_assert((SELECT count(*)=1 FROM admin_auth.sessions WHERE idle_expires_at-issued_at=interval '15 minutes'
    AND expires_at-issued_at=interval '8 hours') AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='admin_signin' AND outcome='success')
    AND (SELECT count(*)=3 FROM admin_auth.audit_events WHERE action='admin_signin' AND outcome='failure')
    AND (SELECT sign_count=2 FROM admin_auth.credentials WHERE credential_id=sha256('primary id')),
    'Concurrent sign-in changed counters or issued unexpected sessions/audits');
SELECT gen_random_uuid() AS second_admin
\gset
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status)
    VALUES (:'second_admin',sha256('second handle'),'Second Admin','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES (sha256('second key'),:'second_admin',sha256('second public'),now());
INSERT INTO admin_auth.sessions(session_digest,principal_id,authorization_version,issued_at,idle_expires_at,expires_at)
    VALUES (sha256('second live'),:'second_admin',1,now(),now()+interval '15 minutes',now()+interval '8 hours'),
           (sha256('idle'),:staff,2,now()-interval '16 minutes',now()-interval '1 minute',now()+interval '7 hours');
INSERT INTO admin_signin.session_keys(session_digest,credential_id,csrf_digest)
    VALUES (sha256('second live'),sha256('second key'),sha256('second csrf')),
           (sha256('idle'),sha256('primary id'),sha256('idle csrf'));
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert((SELECT principal_id=:staff AND display_label='Platform Staff' AND platform_role='PLATFORM_OWNER'
    FROM admin_signin.whoami(sha256('racing session'))),'Session identity mismatch');
BEGIN;
SELECT public.options('other','other browser');
SELECT public.signin_assert(public.finish('other','other browser','other session',3,2),'Second session failed');
SELECT public.signin_assert(admin_signin.other_sessions(sha256('unknown'),NULL) IS NULL
    AND admin_signin.other_sessions(sha256('racing session'),sha256('wrong')) IS NULL
    AND admin_signin.other_sessions(sha256('racing session'),NULL)=1,'Unexpected session access');
SELECT public.signin_assert(admin_signin.other_sessions(sha256('racing session'),sha256('racing session csrf'))=1,
    'Failed to revoke the other session');
SELECT public.signin_assert(admin_signin.other_sessions(sha256('other session'),NULL) IS NULL
    AND admin_signin.other_sessions(sha256('racing session'),NULL)=0
    AND admin_signin.other_sessions(sha256('racing session'),sha256('racing session csrf'))=0
    AND admin_signin.console_audit(sha256('racing session')) @> '[{"action":"other_sessions_revoked"}]',
    'Revocation was not isolated, audited or idempotent');
SELECT public.signin_assert(admin_signin.other_sessions(sha256('second live'),NULL)=0,
    'Another Admin lost access');
SELECT public.signin_assert(admin_signin.console_settings(sha256('unknown')) IS NULL
    AND admin_signin.console_audit(sha256('unknown')) IS NULL
    AND NOT admin_signin.set_console_setting(sha256('racing session'),sha256('wrong'),'operator_label',
        '{"login":"umnia_recover_signin_ci","label":"QA"}'),'Console accepted invalid session or CSRF');
SELECT public.signin_assert(admin_signin.set_console_setting(sha256('racing session'),sha256('racing session csrf'),
    'operator_label','{"login":"umnia_recover_signin_ci","label":"QA"}'),'Operator label failed');
SELECT public.signin_assert(admin_signin.set_console_setting(sha256('racing session'),sha256('racing session csrf'),
    'ai_router','{"enabled":true,"base_url":"http://localhost:20127/v1","model":"fixture"}'),'Router save failed');
SELECT public.signin_assert(NOT admin_signin.set_console_setting(sha256('racing session'),sha256('racing session csrf'),
    'ai_router','{"enabled":true,"base_url":"http://localhost:20127/v1","model":"fixture","key":"forbidden"}')
    AND NOT admin_signin.set_console_setting(sha256('racing session'),sha256('racing session csrf'),
    'ai_router','{"enabled":true,"base_url":"http://example.invalid/v1","model":"fixture"}')
    AND admin_signin.console_settings(sha256('racing session')) @> '{"ai_router":{"model":"fixture"},"operators":[{"label":"QA"}]}'
    AND admin_signin.console_audit(sha256('racing session')) @> '[{"action":"console_setting_changed"}]',
    'Invalid policy, missing directory or audit');
ROLLBACK;
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.signin_assert((SELECT count(*)=2 FROM admin_auth.sessions
    WHERE session_digest IN (sha256('idle'),sha256('second live')) AND revoked_at IS NULL),'Control session changed');
DELETE FROM admin_auth.sessions WHERE session_digest IN (sha256('idle'),sha256('second live'));
DELETE FROM admin_auth.credentials WHERE principal_id=:'second_admin';
DELETE FROM admin_auth.principals WHERE id=:'second_admin';
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.options('counter','counter cookie');
SELECT public.signin_assert(NOT public.finish('counter','counter cookie','new',2,2),'Counter anomaly accepted');
SELECT public.options('rotate','rotate cookie');
SELECT public.signin_assert(public.finish('rotate','rotate cookie','rotated',3,2,'racing session'),'Reauthentication failed');
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('racing session')))
    AND EXISTS (SELECT FROM admin_signin.whoami(sha256('rotated'))),'Rotation left old session alive');
SELECT public.signin_assert(NOT admin_signin.logout(sha256('rotated'),sha256('racing session csrf'))
    AND EXISTS (SELECT FROM admin_signin.whoami(sha256('rotated'))),'Cross-session CSRF accepted');
SELECT public.signin_assert(admin_signin.logout(sha256('rotated'),sha256('rotated csrf')),'Logout failed');
SELECT public.signin_assert(admin_signin.logout(sha256('rotated'),NULL) AND NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('rotated'))),
    'Logout replay failed');
SELECT public.options('spare','spare cookie');
SELECT public.signin_assert(admin_signin.finish_login(sha256('spare'),sha256('spare cookie'),:origin,
    sha256('spare id'),sha256('staff handle'),sha256('spare key'),2,0,sha256('spare session'),sha256('spare csrf'),NULL),
    'Zero-counter spare sign-in failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.credentials SET revoked_at=clock_timestamp() WHERE credential_id=sha256('spare id');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('spare session'))),'Session survived credential revocation');
SELECT public.options('idle','idle cookie');
SELECT public.finish('idle','idle cookie','idle session',4,2);
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.sessions SET issued_at=now()-interval '20 minutes',idle_expires_at=now()-interval '1 minute' WHERE session_digest=sha256('idle session');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('idle session'))),'Expired idle session renewed');
SELECT public.options('absolute','absolute cookie');
SELECT public.finish('absolute','absolute cookie','absolute session',5,2);
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.sessions SET issued_at=now()-interval '7 hours 59 minutes',expires_at=now()+interval '1 minute',
    idle_expires_at=now()+interval '30 seconds' WHERE session_digest=sha256('absolute session');
SELECT expires_at AS cutoff FROM admin_auth.sessions WHERE session_digest=sha256('absolute session')
\gset
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert((SELECT expires_at=:'cutoff' FROM admin_signin.whoami(sha256('absolute session'))),'Idle renewal exceeded absolute expiry');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='disabled' WHERE id=:staff;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('absolute session'))),'Disabled principal retained session');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='active',authorization_version=3 WHERE id=:staff;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('absolute session'))),'Obsolete session version accepted');
SELECT public.options('restore survivor','before');
SELECT public.signin_assert(public.finish('restore survivor','before','last session',6,3),'Sign-in before invalidation failed');
SELECT public.options('before restore','restore cookie');
\connect umnia_admin umnia_recover_signin_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.signin_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(sha256('last session')))
    AND NOT public.finish('before restore','restore cookie','must fail',7,3),'Restore retained a live session or pending challenge');
SELECT public.signin_assert((SELECT count(*)=5 FROM generate_series(1,7) n WHERE public.options('bounded'||n,'one browser')),'Per-browser limit failed');
SELECT public.signin_assert((SELECT count(*)<60 FROM generate_series(1,61) n WHERE public.options('global'||n,'binding'||n)),'Global issuance limit failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.signin_assert((SELECT count(*)<=60 FROM admin_auth.challenges WHERE issued_at>clock_timestamp()-interval '1 minute')
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='admin_signin' AND reason='signature counter did not advance')
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='admin_logout')
    AND NOT EXISTS (SELECT FROM admin_auth.challenges WHERE challenge_digest=sha256('before restore') AND consumed_at IS NULL),
    'Rate, restore or audit evidence incorrect');
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.signin_assert(boolean,text),public.options(text,text),public.finish(text,text,text,bigint,bigint,text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.challenges WHERE purpose='login';
DELETE FROM admin_auth.sessions WHERE principal_id=:staff;
DELETE FROM admin_auth.credentials WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE action IN ('admin_signin','admin_logout') OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id=:staff;
DROP ROLE umnia_recover_signin_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
