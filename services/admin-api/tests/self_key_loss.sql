-- Disposable Admin database, genuine SCRAM for the existing normal listener.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''cf75b520-6a3f-4125-81a5-a82df7bc93b0'''
\set other '''e7331119-151e-4962-8b71-650228977688'''
\set restore_case '''6cdcb438-cb2e-4935-a932-e20f1bec593a'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.sessions) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Self-service key loss requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_self_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_self_ci;
CREATE FUNCTION public.self_assert(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
CREATE FUNCTION public.h(t text) RETURNS bytea LANGUAGE sql IMMUTABLE AS $$ SELECT sha256(convert_to(t,'UTF8')) $$;
CREATE FUNCTION public.self_signin(token text,handle text,credential text,old_token text DEFAULT NULL,version bigint DEFAULT 1,ctr bigint DEFAULT 0)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    origin constant text := 'https://rootumnia.localhost:8443';
    ch bytea := public.h(token||' login');
    browser bytea := public.h(token||' browser');
BEGIN
    IF NOT admin_signin.begin_login(ch,browser,origin) THEN RETURN false; END IF;
    RETURN admin_signin.finish_login(ch,browser,origin,public.h(credential),public.h(handle),public.h(credential||' key'),version,ctr,
        public.h(token),public.h(token||' csrf'),public.h(old_token));
END $$;
CREATE FUNCTION public.self_options(token text,ch text) RETURNS bytea LANGUAGE sql AS $$
    SELECT admin_signin.begin_key_loss(public.h(token),public.h(token||' csrf'),public.h(ch))
$$;
CREATE FUNCTION public.self_finish(token text,ch text,id text,ctr bigint,version bigint DEFAULT 1)
RETURNS boolean LANGUAGE sql AS $$
    SELECT admin_signin.finish_key_loss(public.h(token),public.h(token||' csrf'),public.h(ch),public.h(id),public.h(id||' key'),version,ctr)
$$;
SELECT public.self_assert(NOT EXISTS (SELECT FROM (VALUES ('umnia_admin'),('umnia_admin_redeemer'),('umnia_admin_initial_redeemer'),
    ('umnia_admin_enrollment'),('umnia_admin_grant_issuer'),('umnia_recover_self_ci')) v(role_name)
    WHERE has_function_privilege(role_name,'admin_signin.finish_key_loss(bytea,bytea,bytea,bytea,bytea,bigint,bigint)','EXECUTE'))
    AND NOT has_function_privilege('umnia_admin_signin','admin_auth.revoke_lost_key(uuid,bigint,bytea,bytea)','EXECUTE')
    AND NOT has_table_privilege('umnia_admin_signin','admin_signin.key_loss_challenges','SELECT,UPDATE,DELETE,INSERT'),
    'Unexpected key loss authority');
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status) VALUES
    (:staff,public.h('staff'),'Staff','PLATFORM_OWNER','active'),(:other,public.h('other'),'Other','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at) VALUES
    (public.h('a'),:staff,public.h('a key'),now()),(public.h('b'),:staff,public.h('b key'),now()),
    (public.h('x'),:other,public.h('x key'),now()),(public.h('y'),:other,public.h('y key'),now());
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_assert(public.self_signin('s1','staff','a',NULL,1,1) AND public.self_signin('s2','staff','b')
    AND public.self_signin('s3','other','x'),'Fixture session setup failed');
SELECT public.self_assert(admin_signin.begin_key_loss(public.h('s1'),public.h('s2 csrf'),public.h('wrong')) IS NULL,'Wrong CSRF issued options');
SELECT public.self_assert(public.self_options('s1','old')=public.h('a') AND public.self_options('s1','new')=public.h('a'),'Survivor options incorrect');
SELECT public.self_assert(NOT public.self_finish('s1','old','a',2)
    AND NOT EXISTS (SELECT FROM admin_signin.key_loss_key(public.h('s1'),public.h('s1 csrf'),public.h('new'),public.h('b')))
    AND NOT EXISTS (SELECT FROM admin_signin.key_loss_key(public.h('s2'),public.h('s2 csrf'),public.h('new'),public.h('a')))
    AND NOT public.self_finish('s2','new','a',2)
    AND NOT admin_signin.finish_key_loss(public.h('s1'),public.h('s2 csrf'),public.h('new'),public.h('a'),public.h('a key'),1,2)
    AND NOT public.self_finish('s3','new','a',2),'Stale challenge or wrong session, key or CSRF crossed binding');
SELECT public.self_assert((SELECT public_key_cose=public.h('a key') AND user_handle=public.h('staff') AND authorization_version=1
    FROM admin_signin.key_loss_key(public.h('s1'),public.h('s1 csrf'),public.h('new'),public.h('a'))),'Bound proof lookup failed');
SELECT public.self_assert(NOT public.self_finish('s1','new','b',1) AND NOT public.self_finish('s1','new','a',2),'Wrong-key proof or replay accepted');
SELECT public.self_options('s1','counter failure');
SELECT public.self_assert(NOT public.self_finish('s1','counter failure','a',1),'Counter rollback accepted');
SELECT public.self_options('s1','bad key');
SELECT public.self_assert(NOT admin_signin.finish_key_loss(public.h('s1'),public.h('s1 csrf'),public.h('bad key'),public.h('a'),public.h('other key'),1,2),
    'Verification key changed between lookup and finish');
SELECT public.self_options('s1','old version');
SELECT public.self_assert(NOT public.self_finish('s1','old version','a',2,2) AND public.self_options('s2','sixth') IS NULL,
    'Stale version accepted or principal-wide rate limit failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_signin.key_loss_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_assert(public.self_options('s1','changed pair')=public.h('a'),'Changed-pair fixture failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES (public.h('unexpected third'),:staff,public.h('third key'),now());
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_assert(NOT public.self_finish('s1','changed pair','a',2),'Fresh proof revoked a changed pair');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.self_assert((SELECT sign_count=1 AND revoked_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('a'))
    AND (SELECT revoked_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('b'))
    AND (SELECT authorization_version=1 FROM admin_auth.principals WHERE id=:staff),'Rejected proof changed counter or authority');
DELETE FROM admin_auth.credentials WHERE credential_id=public.h('unexpected third');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_options('s2','expired');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_signin.key_loss_challenges SET issued_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute'
    WHERE challenge_digest=public.h('expired');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_assert(NOT public.self_finish('s2','expired','b',0),'Expired proof accepted');
SELECT public.self_options('s2','logout');
SELECT public.self_assert(admin_signin.logout(public.h('s2'),public.h('s2 csrf')) AND NOT public.self_finish('s2','logout','b',0),
    'Logged-out session remained usable');
SELECT public.self_options('s1','rotation');
SELECT public.self_assert(public.self_signin('rotated','staff','a','s1',1,2) AND NOT public.self_finish('s1','rotation','a',3),
    'Reauthentication retained old challenge');
SELECT public.self_assert(public.self_options('rotated','racing proof')=public.h('a'),'Rotated session options failed');
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_signin
\setenv PGDATABASE umnia_admin
\! set -eu; prove() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT public.self_finish('rotated','racing proof','a',3); SELECT pg_sleep(0.2); COMMIT;"; }; prove & pid=$!; prove && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent loss confirmation failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT public.self_assert(NOT EXISTS (SELECT FROM admin_signin.whoami(public.h('rotated')))
    AND EXISTS (SELECT FROM admin_signin.whoami(public.h('s3')))
    AND NOT public.self_finish('rotated','racing proof','a',4) AND NOT public.self_signin('lost attempt','staff','b',NULL,2,0)
    AND public.self_signin('survivor return','staff','a',NULL,2,4)
    AND public.self_options('survivor return','cannot lose last') IS NULL,'Loss revocation or surviving-key reauthentication failed');
SELECT public.self_options('s3','restore');
\connect umnia_admin umnia_recover_self_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.self_assert(NOT public.self_finish('s3','restore','x',0),'Restore retained key loss challenge');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.self_assert((SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='admin_lost_key_revoked'
    AND operator_identity='umnia_admin_signin' AND target_principal_id=:staff)
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='admin_key_loss_proof' AND reason='signature counter did not advance')
    AND (SELECT sign_count=4 FROM admin_auth.credentials WHERE credential_id=public.h('a'))
    AND (SELECT authorization_version=3 FROM admin_auth.principals WHERE id=:staff),'Proof counter/version/audit did not commit exactly once');
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.self_assert(boolean,text),public.self_signin(text,text,text,text,bigint,bigint),
    public.self_options(text,text),public.self_finish(text,text,text,bigint,bigint),public.h(text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.sessions WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.credentials WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.challenges WHERE purpose='login';
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:staff,:other) OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_recover_self_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
