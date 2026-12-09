-- Disposable Admin database, genuine SCRAM for the existing normal listener. Digests and
-- COSE bytes are synthetic: the SQL layer stores keys and never verifies signatures.
-- Challenge tag T names the authorize row h(T), the register row h(T||' reg') and the prove row h(T||' prove').
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''0d8f3c1e-5b7a-4f42-9c6e-2a1b4e7d9f30'''
\set other '''7a2e9b14-c3d5-4e6f-8a01-b2c3d4e5f607'''
\set restore_case '''3f6a8d2c-1e4b-4c7a-9d5e-6b8f0a2c4e17'''
\set origin '''https://rootumnia.localhost:8443'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.sessions) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM admin_signin.replacement_challenges)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_signin' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Key replacement test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_replace_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_recovery TO umnia_recover_replace_ci;
CREATE FUNCTION public.rp_assert(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
CREATE FUNCTION public.h(t text) RETURNS bytea LANGUAGE sql IMMUTABLE AS $$ SELECT sha256(convert_to(t,'UTF8')) $$;
CREATE FUNCTION public.rp_same(ids bytea[],expected bytea[]) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT ids @> expected AND ids <@ expected AND cardinality(ids)=cardinality(expected) $$;
CREATE FUNCTION public.rp_signin(token text,handle text,credential text,version bigint,ctr bigint) RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    origin constant text := 'https://rootumnia.localhost:8443';
BEGIN
    IF NOT admin_signin.begin_login(public.h(token||' login'),public.h(token||' browser'),origin) THEN RETURN false; END IF;
    RETURN admin_signin.finish_login(public.h(token||' login'),public.h(token||' browser'),origin,public.h(credential),public.h(handle),
        public.h(credential||' key'),version,ctr,public.h(token),public.h(token||' csrf'),NULL);
END $$;
CREATE FUNCTION public.rp_begin(token text,ch text) RETURNS bytea LANGUAGE sql AS $$
    SELECT admin_signin.begin_key_replacement(public.h(token),public.h(token||' csrf'),public.h(ch)) $$;
CREATE FUNCTION public.rp_authorize(token text,ch text,id text,ctr bigint,version bigint DEFAULT 1) RETURNS bytea[] LANGUAGE sql AS $$
    SELECT r.exclude_ids FROM admin_signin.authorize_key_replacement(public.h(token),public.h(token||' csrf'),public.h(ch),
        public.h(id),public.h(id||' key'),version,ctr,public.h(ch||' reg')) r WHERE r.user_handle IS NOT NULL $$;
CREATE FUNCTION public.rp_ready(token text,ch text,survivor text,ctr bigint) RETURNS bytea[] LANGUAGE plpgsql AS $$
BEGIN
    IF public.rp_begin(token,ch) IS DISTINCT FROM public.h(survivor) THEN RETURN NULL; END IF;
    RETURN public.rp_authorize(token,ch,survivor,ctr);
END $$;
CREATE FUNCTION public.rp_register(token text,ch text,id text,ctr bigint,cose text DEFAULT NULL) RETURNS boolean LANGUAGE sql AS $$
    SELECT admin_signin.register_key_replacement(public.h(token),public.h(token||' csrf'),public.h(ch||' reg'),public.h(id),
        public.h(coalesce(cose,id||' key')),ctr,public.h(ch||' prove')) $$;
CREATE FUNCTION public.rp_finish(token text,ch text,id text,ctr bigint,version bigint DEFAULT 1) RETURNS boolean LANGUAGE sql AS $$
    SELECT admin_signin.finish_key_replacement(public.h(token),public.h(token||' csrf'),public.h(ch||' prove'),public.h(id),
        public.h(id||' key'),version,ctr) $$;
-- Privileges: only the dedicated sign-in login executes the definer functions; nobody reads the table.
WITH fn(proc) AS (VALUES ('admin_signin.begin_key_replacement(bytea,bytea,bytea)'::regprocedure),
        ('admin_signin.replacement_key(bytea,bytea,bytea,bytea)'::regprocedure),
        ('admin_signin.authorize_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bigint,bytea)'::regprocedure),
        ('admin_signin.register_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bytea)'::regprocedure),
        ('admin_signin.finish_key_replacement(bytea,bytea,bytea,bytea,bytea,bigint,bigint)'::regprocedure)),
    foreign_role(role_name) AS (VALUES ('umnia_admin'),('umnia_admin_redeemer'),('umnia_admin_initial_redeemer'),
        ('umnia_admin_enrollment'),('umnia_admin_grant_issuer'),('umnia_admin_recovery'),('umnia_recover_replace_ci'))
SELECT public.rp_assert(NOT EXISTS (SELECT FROM fn,foreign_role WHERE has_function_privilege(foreign_role.role_name,fn.proc,'EXECUTE'))
    AND NOT EXISTS (SELECT FROM fn JOIN pg_proc p ON p.oid=fn.proc WHERE NOT p.prosecdef
        OR p.proowner<>'umnia_admin_migrator'::regrole OR NOT has_function_privilege('umnia_admin_signin',fn.proc,'EXECUTE'))
    AND NOT has_table_privilege('umnia_admin_signin','admin_signin.replacement_challenges','SELECT,INSERT,UPDATE,DELETE')
    AND (SELECT relowner='umnia_admin_migrator'::regrole FROM pg_class WHERE oid='admin_signin.replacement_challenges'::regclass)
    AND NOT EXISTS (SELECT FROM pg_class c,LATERAL aclexplode(c.relacl) a
        WHERE c.oid='admin_signin.replacement_challenges'::regclass AND a.grantee<>c.relowner),
    'Unexpected key replacement authority');
SET SESSION AUTHORIZATION umnia_admin_signin;
DO $$ BEGIN
    BEGIN PERFORM admin_signin.begin_key_replacement(public.h('imp'),public.h('imp csrf'),public.h('imp ch'));
    EXCEPTION WHEN insufficient_privilege THEN RETURN; END;
    RAISE EXCEPTION 'Key replacement accepted an impersonated runtime';
END $$;
RESET SESSION AUTHORIZATION;
-- Fixture: staff has one verified live survivor (a) and one verified revoked key (old). Other has two
-- verified keys. The staged key uses an 'enroll' grant so bind_issued_grant (recover only) never fires.
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status) VALUES
    (:staff,public.h('staff'),'Staff','PLATFORM_OWNER','active'),(:other,public.h('other'),'Other','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at,revoked_at) VALUES
    (public.h('a'),:staff,public.h('a key'),now(),NULL),(public.h('old'),:staff,public.h('old key'),now()-interval '1 hour','2020-01-01 UTC'),
    (public.h('x'),:other,public.h('x key'),now(),NULL),(public.h('y'),:other,public.h('y key'),now(),NULL);
INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
    VALUES (public.h('staged grant'),:other,'enroll',now()+interval '1 hour');
INSERT INTO admin_initial.redemptions(grant_digest,principal_id,authorization_version,session_digest,expires_at)
    VALUES (public.h('staged grant'),:other,1,public.h('staged bearer'),now()+interval '1 hour');
INSERT INTO admin_initial.staged_keys(grant_digest,slot,credential_id,public_key_cose,sign_count)
    VALUES (public.h('staged grant'),1,public.h('staged'),public.h('staged key'),0);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_signin('s1','staff','a',1,1) AND public.rp_signin('s2','staff','a',1,2)
    AND public.rp_signin('ox','other','x',1,1) AND public.rp_signin('oy','other','y',1,1),'Fixture sign-in failed');
-- Eligibility (D1), CSRF and malformed challenges never issue options.
SELECT public.rp_assert(public.rp_begin('ox','two keys x') IS NULL AND public.rp_begin('oy','two keys y') IS NULL
    AND admin_signin.begin_key_replacement(public.h('s1'),public.h('s2 csrf'),public.h('wrong csrf')) IS NULL
    AND admin_signin.begin_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('s1')) IS NULL
    AND admin_signin.begin_key_replacement(public.h('s1'),public.h('s1 csrf'),'\x01'::bytea) IS NULL
    AND admin_signin.begin_key_replacement(public.h('s1'),public.h('s1 csrf'),NULL) IS NULL,
    'Ineligible principal, wrong CSRF or malformed challenge issued options');
SELECT public.rp_assert(public.rp_begin('s1','t1')=public.h('a'),'Survivor options failed');
SELECT public.rp_assert((SELECT public_key_cose=public.h('a key') AND user_handle=public.h('staff') AND authorization_version=1
        FROM admin_signin.replacement_key(public.h('s1'),public.h('s1 csrf'),public.h('t1'),public.h('a')))
    AND NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('s1'),public.h('s1 csrf'),public.h('t1'),public.h('old')))
    AND NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('s2'),public.h('s2 csrf'),public.h('t1'),public.h('a')))
    AND NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('s1'),public.h('s2 csrf'),public.h('t1'),public.h('a'))),
    'Survivor lookup ignored session, CSRF or key binding');
SELECT public.rp_assert(NOT admin_signin.register_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('t1'),
        public.h('t1 new'),public.h('t1 new key'),0,public.h('t1 prove'))
    AND NOT admin_signin.finish_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('t1'),public.h('a'),public.h('a key'),1,10),
    'Authorize challenge accepted out of purpose order');
SELECT public.rp_assert(public.rp_begin('s1','t2')=public.h('a') AND NOT EXISTS (SELECT FROM admin_signin.authorize_key_replacement(
        public.h('s1'),public.h('s2 csrf'),public.h('t2'),public.h('a'),public.h('a key'),1,11,public.h('t2 reg')) WHERE user_handle IS NOT NULL),
    'Cross-session CSRF authorized replacement');
SELECT public.rp_assert(public.rp_begin('s1','t3')=public.h('a') AND public.rp_authorize('s1','t3','a',12,2) IS NULL
    AND public.rp_authorize('s1','t3','a',13) IS NULL,'Stale version or reused authorize challenge accepted');
SELECT public.rp_assert(public.rp_ready('s1','t4','a',2) IS NULL,'Survivor counter rollback accepted');
SELECT public.rp_assert(public.rp_begin('s1','t5')=public.h('a'),'Principal-wide options throttle failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose) VALUES (public.h('tp'),:staff,public.h('tp key'));
\connect umnia_admin umnia_admin_signin :issuer_host
-- One pending key still passes eligibility, so only the throttle refuses here.
SELECT public.rp_assert(public.rp_begin('s2','t6') IS NULL,'Principal-wide options throttle failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT revoked_at IS NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('tp'))
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action='admin_key_replacement_abandoned'),
    'Throttled options retired a pending key');
DELETE FROM admin_auth.credentials WHERE credential_id=public.h('tp');
SELECT public.rp_assert((SELECT sign_count=2 FROM admin_auth.credentials WHERE credential_id=public.h('a'))
    AND (SELECT count(*)=4 FROM admin_auth.credentials) AND (SELECT authorization_version=1 FROM admin_auth.principals WHERE id=:staff)
    AND (SELECT count(*)=5 FROM admin_signin.replacement_challenges WHERE principal_id=:staff AND purpose='authorize')
    AND (SELECT count(*)=5 FROM admin_signin.replacement_challenges),'Rejected authorization changed counter, keys, version or rows');
-- Age every row out of the one-minute throttle window; shifting both columns keeps the row CHECKs valid.
UPDATE admin_signin.replacement_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_begin('s2','r1')=public.h('a') AND public.rp_begin('s1','r2')=public.h('a')
    AND public.rp_authorize('s2','r1','a',14) IS NULL,'Latest options did not invalidate an earlier tab');
SELECT public.rp_assert((SELECT user_handle=public.h('staff') AND public.rp_same(exclude_ids,ARRAY[public.h('a'),public.h('old')])
    FROM admin_signin.authorize_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('r2'),public.h('a'),public.h('a key'),1,15,
        public.h('r2 reg'))),'Survivor proof did not return the verified exclusion list');
SELECT public.rp_assert(NOT EXISTS (SELECT FROM admin_signin.authorize_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('r2 reg'),
        public.h('a'),public.h('a key'),1,16,public.h('r2 again')) WHERE user_handle IS NOT NULL)
    AND NOT admin_signin.finish_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('r2 reg'),public.h('a'),public.h('a key'),1,17),
    'Register challenge accepted out of purpose order');
SELECT public.rp_assert(public.rp_ready('s1','d1','a',18) IS NOT NULL AND NOT public.rp_register('s1','d1','x',0,'d1 key')
    AND public.rp_ready('s1','d2','a',19) IS NOT NULL AND NOT public.rp_register('s1','d2','staged',0,'d2 key'),
    'Duplicate live or staged credential ID registered');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_signin.replacement_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
SELECT count(*) AS proof_failures FROM admin_auth.audit_events
    WHERE target_principal_id=:staff AND action='admin_key_replacement_proof' AND outcome='failure'
\gset
\connect umnia_admin umnia_admin_signin :issuer_host
-- Every call below that finds its open row consumes it and writes exactly one failure audit (reject path uses NULL args).
SELECT public.rp_assert(public.rp_begin('s1','na')=public.h('a') AND NOT EXISTS (SELECT FROM admin_signin.authorize_key_replacement(
        public.h('s1'),public.h('s1 csrf'),public.h('na'),NULL,NULL,NULL,NULL,NULL) WHERE user_handle IS NOT NULL)
    AND public.rp_authorize('s1','na','a',20) IS NULL,'Rejected survivor proof left a live challenge');
SELECT public.rp_assert(public.rp_ready('s1','d3','a',21) IS NOT NULL AND NOT public.rp_register('s1','d3','d3',0,'x key')
    AND public.rp_ready('s1','d4','a',22) IS NOT NULL AND NOT public.rp_register('s1','d4','d4',0,'old key')
    AND public.rp_ready('s1','d5','a',23) IS NOT NULL AND NOT public.rp_register('s1','d5','d5',0,'staged key'),
    'Live, revoked or staged public key registered again');
SELECT public.rp_assert(public.rp_ready('s1','d6','a',24) IS NOT NULL AND NOT admin_signin.register_key_replacement(public.h('s1'),
        public.h('s1 csrf'),public.h('d6 reg'),NULL,NULL,NULL,NULL) AND NOT public.rp_register('s1','d6','d6',0),
    'Rejected registration left a live challenge');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT count(*)=:proof_failures+5 FROM admin_auth.audit_events
        WHERE target_principal_id=:staff AND action='admin_key_replacement_proof' AND outcome='failure')
    AND (SELECT count(*)=4 FROM admin_auth.credentials)
    AND (SELECT principal_id=:other AND public_key_cose=public.h('x key') FROM admin_auth.credentials WHERE credential_id=public.h('x'))
    AND (SELECT sign_count=24 FROM admin_auth.credentials WHERE credential_id=public.h('a')),
    'Rejected registration changed keys or wrote an unexpected number of failure audits');
UPDATE admin_signin.replacement_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_ready('s1','d7','a',25) IS NOT NULL,'Expiry fixture failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_signin.replacement_challenges SET issued_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute'
    WHERE challenge_digest=public.h('d7 reg');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(NOT public.rp_register('s1','d7','d7',0),'Expired registration challenge accepted');
SELECT public.rp_assert(public.rp_signin('idle','staff','a',1,26) AND public.rp_signin('abs','staff','a',1,27)
    AND public.rp_signin('lo','staff','a',1,28) AND public.rp_begin('idle','iw')=public.h('a'),'Session-state fixture failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.sessions SET issued_at=now()-interval '20 minutes',idle_expires_at=now()-interval '1 minute'
    WHERE session_digest=public.h('idle');
UPDATE admin_auth.sessions SET issued_at=now()-interval '9 hours',idle_expires_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute'
    WHERE session_digest=public.h('abs');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_authorize('idle','iw','a',29) IS NULL AND public.rp_begin('idle','iw2') IS NULL
    AND public.rp_begin('abs','aw') IS NULL AND public.rp_begin('lo','lw')=public.h('a')
    AND admin_signin.logout(public.h('lo'),public.h('lo csrf')) AND public.rp_authorize('lo','lw','a',30) IS NULL
    AND public.rp_begin('lo','lw2') IS NULL AND public.rp_begin('s1','dw')=public.h('a'),
    'Idle, expired or logged-out session kept replacement authority');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='disabled' WHERE id=:staff;
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose) VALUES (public.h('u0'),:staff,public.h('u0 key'));
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_authorize('s1','dw','a',31) IS NULL AND public.rp_begin('s1','dw2') IS NULL,
    'Disabled principal kept replacement authority');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='active' WHERE id=:staff;
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose)
    VALUES (public.h('u1'),:staff,public.h('u1 key')),(public.h('u2'),:staff,public.h('u2 key'));
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_begin('s1','uu') IS NULL,'Two pending keys passed eligibility');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT count(*)=3 FROM admin_auth.credentials WHERE credential_id IN (public.h('u0'),public.h('u1'),public.h('u2'))
        AND principal_id=:staff AND revoked_at IS NULL AND verified_at IS NULL)
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action='admin_key_replacement_abandoned'),
    'Refused options retired a pending key');
DELETE FROM admin_auth.credentials WHERE credential_id IN (public.h('u0'),public.h('u1'),public.h('u2'));
UPDATE admin_signin.replacement_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
\connect umnia_admin umnia_admin_signin :issuer_host
-- Abandon first (R1): the pending key cannot sign in, cannot enable key loss and fails a non-advancing proof.
SELECT public.rp_assert(public.rp_ready('s1','ab1','a',32) IS NOT NULL AND public.rp_register('s1','ab1','p1',5),
    'First replacement registration failed');
SELECT public.rp_assert(admin_signin.begin_login(public.h('pk login'),public.h('pk browser'),:origin)
    AND NOT EXISTS (SELECT FROM admin_signin.login_key(public.h('pk login'),public.h('pk browser'),:origin,public.h('p1'),public.h('staff')))
    AND NOT public.rp_signin('pending','staff','p1',1,6)
    AND admin_signin.begin_key_loss(public.h('s1'),public.h('s1 csrf'),public.h('pending loss')) IS NULL,
    'Pending key opened a session or enabled key loss');
SELECT public.rp_assert(NOT public.rp_finish('s1','ab1','p1',5),'Non-advancing replacement counter accepted');
SELECT public.rp_assert(public.rp_same(public.rp_ready('s1','ab2','a',33),ARRAY[public.h('a'),public.h('old')])
    AND public.rp_register('s1','ab2','p2',0)
    AND NOT admin_signin.finish_key_replacement(public.h('s1'),public.h('s1 csrf'),public.h('ab2 prove'),NULL,NULL,NULL,NULL)
    AND NOT public.rp_finish('s1','ab2','p2',1),'Abandoned retry or rejected proof handling failed');
-- T1a: new options consume an open register row.
SELECT public.rp_assert(public.rp_ready('s1','c1','a',34) IS NOT NULL AND public.rp_begin('s1','c2')=public.h('a')
    AND NOT public.rp_register('s1','c1','c1',0),'New options left the open register row usable');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT count(*) AS t1c_failures FROM admin_auth.audit_events
    WHERE target_principal_id=:staff AND action='admin_key_replacement_proof' AND outcome='failure'
\gset
\connect umnia_admin umnia_admin_signin :issuer_host
-- T1c: proving with the kept key instead of the new key fails and consumes the prove row.
SELECT public.rp_assert(public.rp_authorize('s1','c2','a',35) IS NOT NULL AND public.rp_register('s1','c2','p3',0)
    AND NOT public.rp_finish('s1','c2','a',99) AND NOT public.rp_finish('s1','c2','p3',1),'Kept-key proof handling failed');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT consumed_at IS NOT NULL FROM admin_signin.replacement_challenges WHERE challenge_digest=public.h('c2 prove'))
    AND (SELECT revoked_at IS NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('p3'))
    AND (SELECT sign_count=35 FROM admin_auth.credentials WHERE credential_id=public.h('a'))
    AND (SELECT count(*)=:t1c_failures+1 FROM admin_auth.audit_events
        WHERE target_principal_id=:staff AND action='admin_key_replacement_proof' AND outcome='failure'),
    'Kept-key proof did not consume the row once, or changed the survivor counter');
UPDATE admin_signin.replacement_challenges SET issued_at=issued_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes';
\connect umnia_admin umnia_admin_signin :issuer_host
-- T1b: new options consume an open prove row; its pending key can never be proven, so options retire it.
SELECT public.rp_assert(public.rp_ready('s1','c3','a',36) IS NOT NULL AND public.rp_register('s1','c3','p4',0)
    AND public.rp_begin('s1','c4')=public.h('a') AND NOT public.rp_finish('s1','c3','p4',1),
    'New options left the open prove row usable');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT revoked_at IS NOT NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('p3'))
    AND (SELECT revoked_at IS NOT NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('p4'))
    AND (SELECT count(*)=4 FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action='admin_key_replacement_abandoned'
        AND outcome='success' AND actor_principal_id=:staff AND operator_identity='umnia_admin_signin'),
    'Options did not retire the abandoned pending key');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_same(public.rp_ready('s1','ok','a',37),ARRAY[public.h('a'),public.h('old')])
    AND public.rp_register('s1','ok','n',3),'Replacement registration retry failed');
SELECT public.rp_assert((SELECT public_key_cose=public.h('n key') AND user_handle=public.h('staff') AND authorization_version=1
        FROM admin_signin.replacement_key(public.h('s1'),public.h('s1 csrf'),public.h('ok prove'),public.h('n')))
    AND NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('s1'),public.h('s1 csrf'),public.h('ok prove'),public.h('a')))
    AND NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('s2'),public.h('s2 csrf'),public.h('ok prove'),public.h('n'))),
    'New-key lookup ignored session or key binding');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT revoked_at IS NOT NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('p1'))
    AND (SELECT revoked_at IS NOT NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('p2'))
    AND (SELECT revoked_at IS NULL AND verified_at IS NULL AND sign_count=3 AND principal_id=:staff
        FROM admin_auth.credentials WHERE credential_id=public.h('n'))
    AND (SELECT purpose='prove' AND surviving_credential=public.h('a') AND new_credential=public.h('n') AND consumed_at IS NULL
        FROM admin_signin.replacement_challenges WHERE challenge_digest=public.h('ok prove'))
    AND (SELECT count(*)=4 FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action='admin_key_replacement_abandoned')
    AND (SELECT count(*)=5 FROM admin_auth.audit_events WHERE target_principal_id=:staff
        AND action='admin_key_replacement_registered' AND outcome='success'),
    'Abandoned pending keys were not revoked and audited, or the new key was not staged unverified');
-- Atomic rollback (R2): a failed success audit must undo verification, version, sessions and row consumption.
CREATE FUNCTION public.rp_fail_verified() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'Fixture verified audit failure'; END $$;
CREATE TRIGGER rp_fail_verified BEFORE INSERT ON admin_auth.audit_events FOR EACH ROW
    WHEN (NEW.action='admin_key_replacement_verified') EXECUTE FUNCTION public.rp_fail_verified();
\connect umnia_admin umnia_admin_signin :issuer_host
DO $$ BEGIN
    BEGIN PERFORM public.rp_finish('s1','ok','n',4);
    EXCEPTION WHEN raise_exception THEN
        IF SQLERRM='Fixture verified audit failure' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Replacement verification ignored a failed audit write';
END $$;
\connect umnia_admin :bootstrap_user :bootstrap_host
DROP TRIGGER rp_fail_verified ON admin_auth.audit_events;
DROP FUNCTION public.rp_fail_verified();
SELECT public.rp_assert((SELECT verified_at IS NULL AND sign_count=3 FROM admin_auth.credentials WHERE credential_id=public.h('n'))
    AND (SELECT authorization_version=1 FROM admin_auth.principals WHERE id=:staff)
    AND (SELECT count(*)=2 FROM admin_auth.sessions WHERE session_digest IN (public.h('s1'),public.h('s2')) AND revoked_at IS NULL)
    AND (SELECT consumed_at IS NULL FROM admin_signin.replacement_challenges WHERE challenge_digest=public.h('ok prove'))
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE action='admin_key_replacement_verified'),
    'Partial replacement verification survived transaction rollback');
-- Real concurrency (R3): two writers prove the same row; exactly one commits.
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_signin
\setenv PGDATABASE umnia_admin
\! set -eu; prove() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT public.rp_finish('s1','ok','n',4); SELECT pg_sleep(0.2); COMMIT;"; }; prove & pid=$!; prove && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent replacement proof failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT public.rp_assert(admin_issuance.verified_pair(:staff,public.h('a'),public.h('n'))
    AND (SELECT authorization_version=2 FROM admin_auth.principals WHERE id=:staff)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions WHERE principal_id=:staff AND revoked_at IS NULL)
    AND (SELECT sign_count=4 AND verified_at IS NOT NULL FROM admin_auth.credentials WHERE credential_id=public.h('n'))
    AND (SELECT sign_count=37 AND revoked_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('a'))
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE target_principal_id=:staff
        AND action='admin_key_replacement_verified' AND outcome='success')
    AND (SELECT count(*)=5 FROM admin_auth.audit_events WHERE target_principal_id=:staff
        AND action='admin_key_replacement_registered' AND outcome='success')
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE target_principal_id=:staff AND action IN ('admin_key_replacement_registered',
            'admin_key_replacement_verified','admin_key_replacement_abandoned')
        AND (operator_identity IS DISTINCT FROM 'umnia_admin_signin' OR actor_principal_id IS DISTINCT FROM :staff)),
    'Replacement proof did not commit the verified pair, version, sessions and audit exactly once');
\connect umnia_admin umnia_admin_signin :issuer_host
-- After verify: old sessions are gone, both keys sign in, revoked and abandoned keys do not, and D1 now refuses.
SELECT public.rp_assert(NOT public.rp_finish('s1','ok','n',5) AND NOT EXISTS (SELECT FROM admin_signin.whoami(public.h('s1')))
    AND NOT EXISTS (SELECT FROM admin_signin.whoami(public.h('s2')))
    AND public.rp_signin('after new','staff','n',2,5) AND public.rp_signin('after a','staff','a',2,38)
    AND NOT public.rp_signin('after old','staff','old',2,39) AND NOT public.rp_signin('after p1','staff','p1',2,39)
    AND public.rp_begin('after a','after two keys') IS NULL AND public.rp_begin('after new','after two keys new') IS NULL,
    'Post-replacement sign-in or eligibility incorrect');
-- Restore: give the other principal a single surviving key, stage a pending key, then invalidate.
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.credentials SET revoked_at=clock_timestamp() WHERE credential_id=public.h('y');
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(public.rp_same(public.rp_ready('ox','rs','x',2),ARRAY[public.h('x'),public.h('y')])
    AND public.rp_register('ox','rs','q',0)
    AND EXISTS (SELECT FROM admin_signin.replacement_key(public.h('ox'),public.h('ox csrf'),public.h('rs prove'),public.h('q'))),
    'Restore fixture registration failed');
\connect umnia_admin umnia_recover_replace_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.rp_assert(NOT EXISTS (SELECT FROM admin_signin.replacement_key(public.h('ox'),public.h('ox csrf'),public.h('rs prove'),public.h('q')))
    AND NOT public.rp_finish('ox','rs','q',1) AND NOT public.rp_register('ox','rs','q2',0)
    AND public.rp_authorize('ox','rs','x',3) IS NULL AND public.rp_begin('ox','rs again') IS NULL
    AND public.rp_begin('after a','rs staff') IS NULL,'Restore left replacement authority');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.rp_assert((SELECT revoked_at IS NOT NULL AND verified_at IS NULL FROM admin_auth.credentials WHERE credential_id=public.h('q'))
    AND NOT EXISTS (SELECT FROM admin_auth.credentials WHERE revoked_at IS NULL)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions WHERE revoked_at IS NULL)
    AND NOT EXISTS (SELECT FROM admin_auth.audit_events WHERE target_principal_id=:other AND action='admin_key_replacement_verified'),
    'Restore did not revoke the pending replacement key');
-- Cleanup (R4/F2): grants cascade to redemptions and staged keys and must go before the principals.
BEGIN;
DROP FUNCTION public.rp_assert(boolean,text),public.h(text),public.rp_same(bytea[],bytea[]),
    public.rp_signin(text,text,text,bigint,bigint),public.rp_begin(text,text),public.rp_authorize(text,text,text,bigint,bigint),
    public.rp_ready(text,text,text,bigint),public.rp_register(text,text,text,bigint,text),public.rp_finish(text,text,text,bigint,bigint);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_signin.replacement_challenges WHERE principal_id IN (:staff,:other);
DELETE FROM admin_signin.key_loss_challenges WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.sessions WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.credentials WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.challenges WHERE purpose='login';
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:staff,:other) OR actor_principal_id IN (:staff,:other)
    OR correlation_id=:restore_case;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id IN (:staff,:other);
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_recover_replace_ci;
COMMIT;
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
\unset fixture_password
\setenv PGPASSWORD
