-- Disposable Admin database with real SCRAM redeemer and issuer connections.
\set bootstrap_user :USER
\set bootstrap_host :HOST
\set staff '''bbc563fa-b2a7-453d-ba11-513d406503ad'''
\set other '''1da13008-5631-447a-a77a-25c94790f21e'''
\set restore_case '''37e4905f-b924-45aa-bbb9-262fcdf19a16'''
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_issuance.current_restore)
       OR EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_admin_initial_redeemer' AND rolcanlogin)
    THEN RAISE EXCEPTION 'Initial key test requires an empty disposable Admin instance'; END IF;
END $$;
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption='scram-sha-256';
ALTER ROLE umnia_admin_initial_redeemer LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_enroll_key_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_key_ci LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_recover_key_ci LOGIN PASSWORD :'fixture_password';
GRANT umnia_admin_enrollment TO umnia_enroll_key_ci;
GRANT umnia_admin_grant_issuer TO umnia_issue_key_ci;
GRANT umnia_admin_recovery TO umnia_recover_key_ci;
CREATE FUNCTION public.initial_key_assert(ok boolean,message text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%',message; END IF;
END $$;
SELECT public.initial_key_assert(NOT has_function_privilege('umnia_admin_redeemer','admin_initial.begin_registration(bytea,bytea)','EXECUTE')
    AND NOT has_function_privilege('umnia_admin_initial_redeemer','admin_initial.lock_principal(bytea)','EXECUTE')
    AND NOT has_table_privilege('umnia_admin_initial_redeemer','admin_initial.staged_keys','SELECT,INSERT,UPDATE,DELETE'),
    'Initial key privileges crossed role boundaries');
INSERT INTO admin_auth.principals(id,user_handle,display_label,platform_role,status) VALUES (:other,sha256('other'),'Other','PLATFORM_OWNER','active');
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose) VALUES (sha256('existing id'),:other,sha256('existing key'));
\connect umnia_admin umnia_enroll_key_ci :issuer_host
SELECT admin_provision.register_pending(:staff,'Pending',sha256('staff'),'fixture case');
\connect umnia_admin umnia_issue_key_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('first grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
\set first 'sha256(''first session'')'
SELECT admin_initial.redeem_initial_grant(sha256('first grant'),:first);
SELECT public.initial_key_assert((SELECT user_handle=sha256('staff') AND exclude_id IS NULL
    FROM admin_initial.begin_registration(:first,sha256('first registration'))),'Incorrect registration options');
SELECT public.initial_key_assert(admin_initial.finish_registration(:first,sha256('first registration'),sha256('abandoned id'),sha256('abandoned key'),0),
    'Initial primary registration failed');
SELECT public.initial_key_assert((SELECT exclude_id=sha256('abandoned id') FROM admin_initial.begin_registration(:first,sha256('interrupted'))),
    'Spare options missing primary ID');
\connect umnia_admin umnia_issue_key_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('second grant'));
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:first,sha256('interrupted'),sha256('spare'),sha256('spare'),0),
    'Reissue retained partial challenge');
\set second 'sha256(''second session'')'
SELECT admin_initial.redeem_initial_grant(sha256('second grant'),:second);
SELECT public.initial_key_assert((SELECT exclude_id IS NULL FROM admin_initial.begin_registration(:second,sha256('dup id'))),'New grant inherited old key');
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('dup id'),sha256('abandoned id'),sha256('other key'),0),'Retired ID reused');
SELECT * FROM admin_initial.begin_registration(:second,sha256('dup cose'));
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('dup cose'),sha256('other id'),sha256('abandoned key'),0),'Retired key reused');
SELECT * FROM admin_initial.begin_registration(:second,sha256('normal id'));
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('normal id'),sha256('existing id'),sha256('other key'),0),'Normal ID reused');
SELECT * FROM admin_initial.begin_registration(:second,sha256('normal cose'));
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('normal cose'),sha256('other id'),sha256('existing key'),0),'Normal key reused');
SELECT * FROM admin_initial.begin_registration(:second,sha256('stale'));
SELECT * FROM admin_initial.begin_registration(:second,sha256('primary'));
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('stale'),sha256('id1'),sha256('key1'),8),'Stale challenge accepted');
SELECT public.initial_key_assert(admin_initial.finish_registration(:second,sha256('primary'),sha256('id1'),sha256('key1'),8),'Primary registration failed');
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('primary'),sha256('other id'),sha256('other key'),8),'Registration replay succeeded');
SELECT public.initial_key_assert(admin_initial.begin_proof(:second,sha256('too early')) IS NULL,'Proof accepted without spare');
SELECT public.initial_key_assert((SELECT exclude_id=sha256('id1') FROM admin_initial.begin_registration(:second,sha256('spare'))),'Wrong primary exclusion');
SELECT public.initial_key_assert(NOT admin_initial.finish_registration(:second,sha256('spare'),sha256('id2'),sha256('key1'),0),'Same key under a second ID accepted');
SELECT * FROM admin_initial.begin_registration(:second,sha256('spare retry'));
SELECT public.initial_key_assert(admin_initial.finish_registration(:second,sha256('spare retry'),sha256('id2'),sha256('key2'),0),'Spare registration failed');
SELECT public.initial_key_assert(NOT EXISTS (SELECT FROM admin_initial.begin_registration(:second,sha256('third'))),'Unexpected third key');
SELECT public.initial_key_assert(admin_initial.begin_proof(:second,sha256('expired challenge'))=sha256('id1'),'Primary not selected for proof');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_initial.redemptions SET challenge_expires_at=clock_timestamp() WHERE session_digest=:second;
WITH copied AS (INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose)
    VALUES (sha256('abandoned id'),:other,sha256('new key')), (sha256('new id'),:other,sha256('key2')) RETURNING 1)
SELECT public.initial_key_assert(NOT EXISTS (SELECT FROM copied),'Canonical registry reused a staged or retired credential');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
SELECT public.initial_key_assert(NOT EXISTS (SELECT FROM admin_initial.proof_key(:second,sha256('expired challenge'),sha256('id1')))
    AND NOT admin_initial.finish_proof(:second,sha256('expired challenge'),sha256('id1'),9),'Expired challenge accepted');
SELECT admin_initial.begin_proof(:second,sha256('counter failure'));
SELECT public.initial_key_assert(NOT admin_initial.finish_proof(:second,sha256('counter failure'),sha256('id1'),8),'Counter rollback accepted');
SELECT public.initial_key_assert(NOT admin_initial.finish_proof(:second,sha256('counter failure'),sha256('id1'),9),'Failed proof challenge reused');
SELECT admin_initial.begin_proof(:second,sha256('proof1'));
SELECT public.initial_key_assert((SELECT public_key_cose=sha256('key1') AND user_handle=sha256('staff')
    FROM admin_initial.proof_key(:second,sha256('proof1'),sha256('id1')))
    AND NOT EXISTS (SELECT FROM admin_initial.proof_key(:second,sha256('proof1'),sha256('id2')))
    AND NOT EXISTS (SELECT FROM admin_initial.proof_key(:first,sha256('proof1'),sha256('id1'))),'Proof lookup crossed key or session boundary');
SELECT public.initial_key_assert(admin_initial.finish_proof(:second,sha256('proof1'),sha256('id1'),9),'Valid primary proof rejected');
SELECT public.initial_key_assert(NOT admin_initial.finish_proof(:second,sha256('proof1'),sha256('id1'),10),'Completed proof replayed');
SELECT public.initial_key_assert(admin_initial.begin_proof(:second,sha256('proof2'))=sha256('id2'),'Spare proof used wrong ID');
SELECT public.initial_key_assert(admin_initial.finish_proof(:second,sha256('proof2'),sha256('id2'),0),'Zero-counter spare proof rejected');
SELECT public.initial_key_assert(admin_initial.begin_proof(:second,sha256('another proof')) IS NULL,'Unexpected third proof');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.initial_key_assert((SELECT count(*)=2 FROM admin_initial.staged_keys WHERE grant_digest=sha256('second grant')
    AND verified_at IS NOT NULL AND retired_at IS NULL) AND (SELECT status='pending' AND authorization_version=1 FROM admin_auth.principals WHERE id=:staff)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions) AND NOT EXISTS (SELECT FROM admin_auth.credentials WHERE principal_id=:staff),'Proof enabled normal access');
\connect umnia_admin umnia_issue_key_ci :issuer_host
SELECT admin_recovery.issue_initial_grant(:staff,sha256('last grant'));
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.initial_key_assert((SELECT count(*)=2 FROM admin_initial.staged_keys WHERE grant_digest=sha256('second grant') AND retired_at IS NOT NULL)
    AND EXISTS (SELECT FROM admin_auth.credentials WHERE credential_id=sha256('existing id') AND revoked_at IS NULL),'Reissue failed to retire only this ceremony');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
\set last 'sha256(''last session'')'
SELECT admin_initial.redeem_initial_grant(sha256('last grant'),:last);
SELECT * FROM admin_initial.begin_registration(:last,sha256('fresh registration'));
SELECT public.initial_key_assert(admin_initial.finish_registration(:last,sha256('fresh registration'),sha256('new-id3'),sha256('new-key3'),0),'Fresh registration rejected');
-- The two live writers use different public keys for the same ID. Exactly one
-- registry may claim it regardless of which transaction reaches the lock first.
SELECT * FROM admin_initial.begin_registration(:last,sha256('racing registration'));
\setenv FIXTURE_BOOTSTRAP_USER :bootstrap_user
\setenv FIXTURE_BOOTSTRAP_HOST :bootstrap_host
\setenv FIXTURE_ISSUER_HOST :issuer_host
\setenv PGDATABASE umnia_admin
\! set -eu; psql -XqAt -v ON_ERROR_STOP=1 -h "$FIXTURE_ISSUER_HOST" -U umnia_admin_initial_redeemer -c "BEGIN; SELECT admin_initial.finish_registration(sha256('last session'),sha256('racing registration'),sha256('racing id'),sha256('initial racing key'),0); SELECT pg_sleep(0.3); COMMIT;" & pid=$!; psql -XqAt -v ON_ERROR_STOP=1 -h "$FIXTURE_BOOTSTRAP_HOST" -U "$FIXTURE_BOOTSTRAP_USER" -c "BEGIN; INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose) VALUES (sha256('racing id'),'1da13008-5631-447a-a77a-25c94790f21e',sha256('canonical racing key')); SELECT pg_sleep(0.3); COMMIT;" && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Concurrent cross-registry claim failed'; END $$;
\endif
\setenv FIXTURE_BOOTSTRAP_USER
\setenv FIXTURE_BOOTSTRAP_HOST
\setenv FIXTURE_ISSUER_HOST
\setenv PGDATABASE
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.initial_key_assert(
    (SELECT count(*) FROM admin_auth.credentials WHERE credential_id=sha256('racing id')) +
    (SELECT count(*) FROM admin_initial.staged_keys WHERE credential_id=sha256('racing id')) = 1,
    'Initial and canonical registries both claimed the same credential ID');
\connect umnia_admin umnia_admin_initial_redeemer :issuer_host
-- Either the spare slot or its proof can be open when restoration interrupts.
SELECT admin_initial.begin_proof(:last,sha256('pending proof'));
SELECT * FROM admin_initial.begin_registration(:last,sha256('restore interrupted'));
\connect umnia_admin umnia_recover_key_ci :issuer_host
SELECT admin_recovery.invalidate_after_restore(:restore_case);
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.initial_key_assert(NOT EXISTS (SELECT FROM admin_initial.staged_keys WHERE retired_at IS NULL)
    AND NOT EXISTS (SELECT FROM admin_initial.redemptions WHERE challenge_digest IS NOT NULL)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions),'Restore retained staging access/challenge');
ALTER ROLE umnia_admin_initial_redeemer NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.initial_key_assert(boolean,text);
DELETE FROM admin_issuance.current_restore WHERE case_id=:restore_case;
DELETE FROM admin_auth.credentials WHERE principal_id=:other;
DELETE FROM admin_auth.enrollment_grants WHERE principal_id=:staff;
DELETE FROM admin_auth.audit_events WHERE target_principal_id=:staff OR correlation_id=:restore_case;
DELETE FROM admin_auth.principals WHERE id IN (:staff,:other);
DROP ROLE umnia_issue_key_ci, umnia_recover_key_ci, umnia_enroll_key_ci;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
