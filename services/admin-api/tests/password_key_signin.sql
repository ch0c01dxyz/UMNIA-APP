-- Disposable Admin instance, invoked exactly like signin.sql.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set origin '''https://rootumnia.localhost:8443'''
\set principal '''260be5d1-f127-4946-a204-3d23b27dd391'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Password-key test requires an empty disposable database'; END IF;
END $$;
CREATE FUNCTION public.assert_pk(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_pk_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_enrollment TO umnia_enroll_pk_ci;
\connect umnia_admin umnia_enroll_pk_ci :issuer_host
SELECT admin_provision.register_pending_u2f(:principal,'Profile',sha256('handle'),'test','local-operator');
SELECT admin_provision.register_pending_u2f(:principal,'Profile',sha256('retry handle'),'test','local-operator');
SELECT admin_provision.register_pending('9cef1735-e6ea-4dc8-8f27-dd7a9b34c9a5','Strict',sha256('strict'),'test');
DO $$ BEGIN
    BEGIN
        PERFORM admin_provision.register_pending_u2f('9cef1735-e6ea-4dc8-8f27-dd7a9b34c9a5','Strict',sha256('strict'),'test','strict-admin');
    EXCEPTION WHEN raise_exception THEN IF SQLERRM='Initial enrollment unavailable for this principal' THEN RETURN; END IF; RAISE;
    END;
    RAISE EXCEPTION 'Converted existing strict principal';
END $$;
\connect umnia_admin :bootstrap_user :bootstrap_host
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES (sha256('id'),:principal,sha256('key'),clock_timestamp());
UPDATE admin_signin.password_profiles SET password_hash='$argon2id$v=19$m=19456,t=2,p=1$'||repeat('A',22)||'$'||repeat('B',43),
    credential_id=sha256('id') WHERE principal_id=:principal;
UPDATE admin_auth.principals SET status='active' WHERE id=:principal;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.assert_pk(NOT has_table_privilege(session_user,'admin_signin.password_profiles','SELECT'),'Direct verifier access');
SELECT public.assert_pk((SELECT count(*)=0 FROM admin_signin.password_key_options('unknown',sha256('none'),sha256('b'),:origin)),'Unknown account');
SELECT public.assert_pk((SELECT count(*)=1 FROM admin_signin.password_key_options('local-operator',sha256('c'),sha256('b'),:origin)
    WHERE credential_id=sha256('id') AND password_hash LIKE '$argon2id$%'),'No profile key returned');
SELECT public.assert_pk(NOT EXISTS (SELECT FROM admin_signin.login_key(sha256('c'),sha256('b'),:origin,sha256('id'),sha256('handle')))
    AND NOT admin_signin.finish_login(sha256('c'),sha256('b'),:origin,sha256('id'),sha256('handle'),sha256('key'),1,1,sha256('s'),sha256('csrf'),NULL),
    'Password profile accepted by strict ceremony');
SELECT public.assert_pk(NOT EXISTS (SELECT FROM admin_signin.password_key_lookup(sha256('c'),sha256('wrong'),:origin,sha256('id')))
    AND EXISTS (SELECT FROM admin_signin.password_key_lookup(sha256('c'),sha256('b'),:origin,sha256('id')) WHERE public_key_cose=sha256('key')),
    'Binding lookup incorrect');
SELECT public.assert_pk(admin_signin.finish_password_key(sha256('c'),sha256('b'),:origin,sha256('id'),sha256('handle'),sha256('key'),1,1,sha256('s'),sha256('csrf'),NULL)
    AND NOT admin_signin.finish_password_key(sha256('c'),sha256('b'),:origin,sha256('id'),sha256('handle'),sha256('key'),1,2,sha256('replay'),sha256('csrf'),NULL),
    'Finish or replay incorrect');
SELECT public.assert_pk(admin_signin.is_password_key_session(sha256('s')) AND EXISTS (SELECT FROM admin_signin.whoami(sha256('s')))
    AND admin_signin.begin_key_replacement(sha256('s'),sha256('csrf'),sha256('replace')) IS NULL,'Session scope incorrect');
-- Exercise retention through the same session and CSRF binding as the local panel.
SELECT public.assert_pk(admin_signin.backup_retention_days(sha256('s'))=7,'Unexpected retention default');
SELECT public.assert_pk(NOT has_table_privilege(session_user,'admin_signin.backup_retention','UPDATE')
    AND NOT has_function_privilege('umnia_admin','admin_signin.set_backup_retention_days(bytea,bytea,integer)','EXECUTE'),
    'Unexpected retention privileges');
SELECT public.assert_pk(admin_signin.backup_retention_days(sha256('wrong')) IS NULL
    AND admin_signin.set_backup_retention_days(sha256('s'),sha256('wrong'),30) IS NULL,'Unbound retention access');
DO $$ BEGIN
    BEGIN
        PERFORM admin_signin.set_backup_retention_days(sha256('s'),sha256('csrf'),0);
        RAISE EXCEPTION 'Accepted zero retention';
    EXCEPTION WHEN invalid_parameter_value THEN NULL; END;
END $$;
SELECT public.assert_pk(admin_signin.set_backup_retention_days(sha256('s'),sha256('csrf'),30)=30,'30 day retention');
SELECT public.assert_pk(admin_signin.set_backup_retention_days(sha256('s'),sha256('csrf'),90)=90,'90 day retention');
SELECT public.assert_pk(admin_signin.set_backup_retention_days(sha256('s'),sha256('csrf'),16)=16,'Custom retention');
SELECT public.assert_pk(admin_signin.backup_retention_days(sha256('s'))=16,'Custom retention persisted');
SELECT public.assert_pk(admin_signin.begin_login(sha256('strict'),sha256('other'),:origin),'Strict options failed');
SELECT public.assert_pk(NOT admin_signin.finish_password_key(sha256('strict'),sha256('other'),:origin,sha256('id'),sha256('handle'),sha256('key'),1,2,sha256('cross'),sha256('csrf'),NULL),'Unbound challenge accepted');
\connect umnia_admin :bootstrap_user :bootstrap_host
INSERT INTO admin_signin.account_blocks VALUES (:principal);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.assert_pk(EXISTS (SELECT FROM admin_signin.password_key_options('local-operator',sha256('suspended'),sha256('browser'),:origin)),
    'Password challenge unavailable');
SELECT public.assert_pk(NOT admin_signin.finish_password_key(sha256('suspended'),sha256('browser'),:origin,
    sha256('id'),sha256('handle'),sha256('key'),1,2,sha256('suspended session'),sha256('proof'),NULL),
    'Blocked password-key login succeeded');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='disabled',authorization_version=authorization_version+1 WHERE id=:principal;
SELECT public.assert_pk(NOT EXISTS (SELECT FROM admin_signin.account_blocks WHERE principal_id=:principal),
    'Stale temporary block after recovery invalidation');
SELECT public.assert_pk((SELECT password_hash IS NULL AND credential_id IS NULL AND account_name='local-operator' FROM admin_signin.password_profiles WHERE principal_id=:principal),'Stale verifier after disable');
SELECT public.assert_pk((SELECT count(*)=3 AND bool_or(reason='days: 90 -> 16') FROM admin_auth.audit_events
    WHERE actor_principal_id=:principal AND action='backup_retention_changed'),'Retention audit mismatch');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.assert_pk(admin_signin.backup_retention_days(sha256('s')) IS NULL
    AND admin_signin.set_backup_retention_days(sha256('s'),sha256('csrf'),3) IS NULL,'Disabled account accessed retention');
\connect umnia_admin :bootstrap_user :bootstrap_host
DELETE FROM admin_auth.audit_events WHERE actor_principal_id=:principal AND action='backup_retention_changed';
UPDATE admin_signin.backup_retention SET days=7;
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
DROP ROLE umnia_enroll_pk_ci;
DELETE FROM admin_auth.challenges WHERE purpose='login';
DELETE FROM admin_auth.sessions WHERE principal_id=:principal;
DELETE FROM admin_signin.password_profiles WHERE principal_id=:principal;
DELETE FROM admin_auth.credentials WHERE principal_id=:principal;
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:principal,'9cef1735-e6ea-4dc8-8f27-dd7a9b34c9a5');
DELETE FROM admin_auth.principals WHERE id IN (:principal,'9cef1735-e6ea-4dc8-8f27-dd7a9b34c9a5');
DROP FUNCTION public.assert_pk(boolean,text);
\unset fixture_password
\setenv PGPASSWORD
