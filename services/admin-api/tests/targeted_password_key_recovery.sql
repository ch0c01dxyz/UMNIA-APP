-- Run on the clean disposable Admin instance, passing a SCRAM issuer_host.
\set boot :USER
\set host :HOST
\set target '''e7b5deb3-f56d-490a-8a9b-ce629e648244'''
\set other '''e6072747-4a6e-4f96-8ab3-217db7f93a05'''
\set loss '''5d4c00dd-f863-4934-b521-8269ccfdac84'''
\set restore '''de315878-34ed-4e0d-9a56-5042a05295e9'''
CREATE FUNCTION public.targeted_assert(ok boolean,msg text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',msg; END IF; END $$;
SELECT public.targeted_assert(NOT EXISTS (SELECT FROM admin_auth.principals) AND NOT EXISTS (SELECT FROM pg_roles
    WHERE rolcanlogin AND rolname IN ('umnia_admin_signin','umnia_admin_account_redeemer','umnia_admin_initial_redeemer')),
    'Requires clean disposable database');
SELECT gen_random_uuid()::text AS pw
\gset
\setenv PGPASSWORD :pw
SET password_encryption='scram-sha-256';
CREATE ROLE umnia_recover_target_ci LOGIN PASSWORD :'pw' IN ROLE umnia_admin_recovery;
CREATE ROLE umnia_issue_target_ci LOGIN PASSWORD :'pw' IN ROLE umnia_admin_grant_issuer;
ALTER ROLE umnia_admin_signin LOGIN PASSWORD :'pw';
ALTER ROLE umnia_admin_account_redeemer LOGIN PASSWORD :'pw';
ALTER ROLE umnia_admin_initial_redeemer LOGIN PASSWORD :'pw';
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status)
    VALUES (:target,sha256('handle-a'),'Target','PLATFORM_OWNER','active'),(:other,sha256('handle-b'),'Other','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose,verified_at)
    VALUES(sha256('old-a'),:target,sha256('old-cose'),now()),(sha256('id-b'),:other,sha256('other-cose'),now());
INSERT INTO admin_signin.password_profiles(principal_id,account_name,password_hash,credential_id)
    VALUES(:target,'local-target','$argon2id$v=19$m=19456,t=2,p=1$'||repeat('A',22)||'$'||repeat('B',43),sha256('old-a'));
INSERT INTO admin_auth.sessions(session_digest,principal_id,authorization_version,issued_at,idle_expires_at,expires_at)
    VALUES(sha256('session-a'),:target,1,now(),now()+interval '10 minutes',now()+interval '1 hour'),
          (sha256('session-b'),:other,1,now(),now()+interval '10 minutes',now()+interval '1 hour');
INSERT INTO admin_signin.session_keys(session_digest,credential_id,csrf_digest)
    VALUES(sha256('session-a'),sha256('old-a'),sha256('csrf-a')),(sha256('session-b'),sha256('id-b'),sha256('csrf-b'));
INSERT INTO admin_auth.enrollment_grants(grant_digest,principal_id,purpose,expires_at)
    VALUES(sha256('previous-grant'),:target,'enroll',now()+interval '10 minutes');
CREATE ROLE umnia_recover_spare_ci LOGIN CONNECTION LIMIT 0 PASSWORD :'pw' IN ROLE umnia_admin_recovery;
CREATE FUNCTION public.permission_input(login text) RETURNS jsonb LANGUAGE sql AS $$
    SELECT jsonb_build_object('login',$1,'role_id',to_regrole($1)::oid::text,'paused',true)
$$;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.permission_input('umnia_recover_target_ci') AS change
\gset
SELECT public.targeted_assert(NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('wrong'),:'change')
    AND NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),public.permission_input('umnia_issue_target_ci'))
    AND NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),:'change'::jsonb||'{"role_id":"0"}'),
    'Invalid operator or proof accepted');
SELECT public.targeted_assert(NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),:'change'),
    'Counted a spare operator with no allowed connections');
\connect umnia_admin :boot :host
ALTER ROLE umnia_recover_spare_ci CONNECTION LIMIT -1;
GRANT umnia_admin_recovery TO umnia_recover_spare_ci WITH INHERIT FALSE;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.targeted_assert(NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),:'change'),
    'Counted a spare operator without inherited recovery permissions');
\connect umnia_admin :boot :host
GRANT umnia_admin_recovery TO umnia_recover_spare_ci WITH INHERIT TRUE;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.targeted_assert(admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),:'change'),
    'Pause failed');
SELECT public.targeted_assert(NOT admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),
    public.permission_input('umnia_recover_spare_ci')) AND admin_signin.console_settings(sha256('session-b'))
    @> '{"operators":[{"login":"umnia_recover_target_ci","paused":true}]}','Last operator paused or status incorrect');
\connect umnia_admin umnia_recover_target_ci :issuer_host
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.approve_password_key_loss(gen_random_uuid(),'e7b5deb3-f56d-490a-8a9b-ce629e648244');
    EXCEPTION WHEN insufficient_privilege THEN RETURN;
    END;
    RAISE EXCEPTION 'Paused operator approved key loss';
END $$;
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.targeted_assert(admin_signin.set_loss_permission(sha256('session-b'),sha256('csrf-b'),
    :'change'::jsonb||'{"paused":false}'),'Resume failed');
SELECT public.targeted_assert(admin_signin.console_audit(sha256('session-b')) @>
    '[{"action":"loss_approval_paused","operator_login":"umnia_recover_target_ci"},{"action":"loss_approval_resumed"}]',
    'Missing operator permission audit');
\connect umnia_admin umnia_recover_target_ci :issuer_host
SELECT admin_recovery.approve_password_key_loss(:loss,:target);
\connect umnia_admin umnia_admin_signin :issuer_host
SELECT public.targeted_assert(NOT EXISTS(SELECT FROM admin_signin.whoami(sha256('session-a')))
    AND EXISTS(SELECT FROM admin_signin.whoami(sha256('session-b')) WHERE principal_id=:other),'Session scope violated');
SELECT public.targeted_assert(NOT has_schema_privilege(session_user,'admin_recovery','USAGE')
    AND NOT has_schema_privilege(session_user,'admin_account_recovery','USAGE'),'Sign-in gained recovery authority');
\connect umnia_admin umnia_issue_target_ci :issuer_host
DO $$ BEGIN
    BEGIN PERFORM admin_recovery.issue_initial_grant('e7b5deb3-f56d-490a-8a9b-ce629e648244',sha256('bad'));
    EXCEPTION WHEN raise_exception THEN IF SQLERRM='Initial enrollment unavailable for this principal' THEN RETURN; END IF; RAISE; END;
    RAISE EXCEPTION 'Initial issuer authorized targeted recovery';
END $$;
\connect umnia_admin :boot :host
UPDATE admin_account_recovery.cases SET approval_deadline=now()-interval '1 second' WHERE case_id=:loss;
\connect umnia_admin umnia_issue_target_ci :issuer_host
DO $$ BEGIN
    BEGIN PERFORM admin_recovery.issue_password_key_loss('5d4c00dd-f863-4934-b521-8269ccfdac84',
        'e7b5deb3-f56d-490a-8a9b-ce629e648244',sha256('expired-approval'));
    EXCEPTION WHEN raise_exception THEN IF SQLERRM='Fresh account recovery approval required' THEN RETURN; END IF; RAISE; END;
    RAISE EXCEPTION 'Expired approval issued a code';
END $$;
\connect umnia_admin umnia_recover_target_ci :issuer_host
SELECT admin_recovery.approve_password_key_loss(:loss,:target);
\connect umnia_admin umnia_issue_target_ci :issuer_host
SELECT admin_recovery.issue_password_key_loss(:loss,:target,sha256('first-grant'));
\connect umnia_admin umnia_admin_account_redeemer :issuer_host
SELECT public.targeted_assert(admin_account_recovery.redeem(sha256('previous-grant'),sha256('bad-session')) IS NULL
    AND NOT has_schema_privilege(session_user,'admin_initial','USAGE'),'Browser accepted ordinary grant');
SELECT public.targeted_assert(admin_account_recovery.redeem(sha256('first-grant'),sha256('first-browser'))=:target,'First receipt failed');
\connect umnia_admin umnia_recover_target_ci :issuer_host
SELECT admin_recovery.approve_password_key_loss(:loss,:target);
\connect umnia_admin umnia_admin_account_redeemer :issuer_host
SELECT public.targeted_assert(admin_account_recovery.principal(sha256('first-browser')) IS NULL,'Fresh approval retained earlier receipt');
\connect umnia_admin umnia_issue_target_ci :issuer_host
SELECT admin_recovery.issue_password_key_loss(:loss,:target,sha256('target-grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.targeted_assert(admin_initial.redeem_initial_grant(sha256('target-grant'),sha256('bad-session')) IS NULL,'Initial browser accepted recovery grant');
\connect umnia_admin umnia_admin_account_redeemer :issuer_host
SELECT public.targeted_assert(admin_account_recovery.redeem(sha256('target-grant'),sha256('target-browser'))=:target,'Targeted redemption failed');
SELECT public.targeted_assert(admin_account_recovery.redeem(sha256('target-grant'),sha256('again')) IS NULL,'Code replayed');
SELECT public.targeted_assert(NOT admin_account_recovery.activate(sha256('target-browser'),repeat('X',98)),'Activation accepted without fresh verified key');
SELECT public.targeted_assert(admin_account_recovery.begin_registration(sha256('target-browser'),sha256('register'))=sha256('handle-a'),'Wrong target');
SELECT public.targeted_assert(NOT admin_account_recovery.finish_registration(sha256('target-browser'),sha256('register'),sha256('new-id'),sha256('old-cose'),0),'Reused lost key');
SELECT admin_account_recovery.begin_registration(sha256('target-browser'),sha256('register-again'));
SELECT public.targeted_assert(admin_account_recovery.finish_registration(sha256('target-browser'),sha256('register-again'),sha256('new-id'),sha256('new-cose'),0),'Registration failed');
SELECT public.targeted_assert(admin_account_recovery.begin_proof(sha256('target-browser'),sha256('proof'))=sha256('new-id'),'Wrong credential selected');
SELECT public.targeted_assert(EXISTS (SELECT FROM admin_account_recovery.proof_key(sha256('target-browser'),sha256('proof'),sha256('new-id'))
    WHERE public_key_cose=sha256('new-cose') AND user_handle=sha256('handle-a')),'Proof lookup failed');
SELECT public.targeted_assert(admin_account_recovery.finish_proof(sha256('target-browser'),sha256('proof'),sha256('new-id'),1),'Proof failed');
SELECT public.targeted_assert(admin_account_recovery.activate(sha256('target-browser'),'$argon2id$v=19$m=19456,t=2,p=1$'||repeat('C',22)||'$'||repeat('D',43)),'Activation failed');
SELECT public.targeted_assert(admin_account_recovery.principal(sha256('target-browser')) IS NULL,'Activation retained live receipt');
\connect umnia_admin :boot :host
SELECT public.targeted_assert((SELECT status='active' AND authorization_version=3 FROM admin_auth.principals WHERE id=:target)
    AND (SELECT credential_id=sha256('new-id') FROM admin_signin.password_profiles WHERE principal_id=:target)
    AND (SELECT revoked_at IS NOT NULL FROM admin_auth.credentials WHERE credential_id=sha256('old-a'))
    AND EXISTS(SELECT FROM admin_auth.audit_events WHERE action='password_key_loss_completed' AND correlation_id=:loss),'Account recovery result incorrect');
\connect umnia_admin umnia_recover_target_ci :issuer_host
SELECT admin_recovery.approve_password_key_loss('1bb303e1-e79e-4741-8166-f40b156f51a9',:target);
\connect umnia_admin umnia_issue_target_ci :issuer_host
SELECT admin_recovery.issue_password_key_loss('1bb303e1-e79e-4741-8166-f40b156f51a9',:target,sha256('before-restore'));
\connect umnia_admin umnia_recover_target_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore);
\connect umnia_admin umnia_admin_account_redeemer :issuer_host
SELECT public.targeted_assert(admin_account_recovery.redeem(sha256('before-restore'),sha256('after-restore')) IS NULL,'Restore retained targeted authority');
\connect umnia_admin :boot :host
ALTER ROLE umnia_admin_account_redeemer NOLOGIN PASSWORD NULL;
ALTER ROLE umnia_admin_initial_redeemer NOLOGIN PASSWORD NULL;
ALTER ROLE umnia_admin_signin NOLOGIN PASSWORD NULL;
DROP ROLE umnia_issue_target_ci,umnia_recover_target_ci,umnia_recover_spare_ci;
DROP FUNCTION public.permission_input(text);
DELETE FROM admin_auth.audit_events WHERE actor_principal_id=:other AND action IN ('loss_approval_paused','loss_approval_resumed');
DELETE FROM admin_account_recovery.cases WHERE principal_id=:target;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:target;
DELETE FROM admin_auth.sessions WHERE principal_id IN (:target,:other);
DELETE FROM admin_signin.password_profiles WHERE principal_id=:target;
DELETE FROM admin_auth.credentials WHERE principal_id IN (:target,:other);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore;
DELETE FROM admin_auth.audit_events WHERE target_principal_id IN (:target,:other) OR correlation_id=:restore;
DELETE FROM admin_auth.principals WHERE id IN (:target,:other);
DROP FUNCTION public.targeted_assert(boolean,text);
\unset pw
\setenv PGPASSWORD
