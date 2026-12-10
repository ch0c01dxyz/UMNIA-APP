-- Disposable empty CI instance only. Issuer checks use a real SCRAM-authenticated connection.
DO $$ BEGIN
    IF EXISTS (SELECT FROM admin_auth.principals) OR EXISTS (SELECT FROM admin_auth.challenges)
       OR EXISTS (SELECT FROM admin_auth.audit_events) OR EXISTS (SELECT FROM admin_issuance.current_restore)
    THEN RAISE EXCEPTION 'Grant test requires an empty disposable Admin instance'; END IF;
END $$;
\set bootstrap_user :USER
\set bootstrap_host :HOST
SELECT gen_random_uuid()::text AS fixture_password
\gset
\setenv PGPASSWORD :fixture_password
SET password_encryption = 'scram-sha-256';
CREATE ROLE umnia_recover_approver LOGIN PASSWORD :'fixture_password';
CREATE ROLE umnia_issue_console LOGIN PASSWORD :'fixture_password';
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
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.approve_restore_grant('9e08733d-4b71-49c1-ae40-6e28320fb138',
                                                    '00000000-0000-4000-8000-000000000001');
    EXCEPTION WHEN insufficient_privilege THEN
        IF SQLERRM='Authenticated recovery operator connection required' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Accepted an unauthenticated or impersonated approver';
END $$;
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
DO $$ BEGIN
    BEGIN
        PERFORM admin_recovery.issue_restore_grant('9e08733d-4b71-49c1-ae40-6e28320fb138',
                              '00000000-0000-4000-8000-000000000001', sha256('fixture-trust'));
    EXCEPTION WHEN insufficient_privilege THEN
        IF SQLERRM='Authenticated issuer connection required' THEN RETURN; END IF;
        RAISE;
    END;
    RAISE EXCEPTION 'Accepted an unauthenticated or impersonated issuer';
END $$;
RESET SESSION AUTHORIZATION;
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff2,'Fresh recovery approval required');
SELECT admin_recovery.issue_restore_grant(:first,:staff1,sha256('fixture-one'));
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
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
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$
BEGIN
    IF EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE revoked_at IS NULL)
    THEN RAISE EXCEPTION 'Replacement approval left the previous grant usable'; END IF;
END $$;
UPDATE admin_issuance.approvals SET expires_at=clock_timestamp()-interval '1 second';
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:first,:staff1);
SELECT admin_recovery.invalidate_after_restore(:second);
SELECT admin_recovery.invalidate_after_restore(:first);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_issue_denied(:first,:staff1,'No current restore for this disabled principal');
SELECT public.fixture_issue_denied(:second,:staff1,'Fresh recovery approval required');
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:second,:staff1);
\connect umnia_admin :bootstrap_user :bootstrap_host
\connect umnia_admin umnia_issue_console :issuer_host
SELECT admin_recovery.issue_restore_grant(:second,:staff1,sha256('fixture-two'));
\connect umnia_admin :bootstrap_user :bootstrap_host
-- Exercise the fixed service identity over a real authenticated connection.
ALTER ROLE umnia_admin_redeemer LOGIN PASSWORD :'fixture_password';
DO $$ BEGIN
    IF has_table_privilege('umnia_admin_redeemer','admin_redemption.bindings','SELECT,INSERT,UPDATE,DELETE')
       OR has_schema_privilege('umnia_admin_redeemer','admin_auth','USAGE')
       OR has_function_privilege('umnia_admin','admin_redemption.redeem_restore_grant(uuid,bytea,bytea)','EXECUTE')
       OR has_function_privilege('umnia_issue_console','admin_redemption.redeem_restore_grant(uuid,bytea,bytea)','EXECUTE')
    THEN RAISE EXCEPTION 'Unexpected redemption privileges'; END IF;
END $$;
SET SESSION AUTHORIZATION umnia_admin_redeemer;
DO $$ BEGIN
    BEGIN
        PERFORM admin_redemption.recovery_principal(NULL,NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN;
    END;
    RAISE EXCEPTION 'Impersonated redeemer was accepted';
END $$;
RESET SESSION AUTHORIZATION;
UPDATE admin_auth.principals SET authorization_version = authorization_version + 1 WHERE id = :staff1;
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.redeem_restore_grant(:second,sha256('fixture-two'),sha256('stale version')) IS NULL AS stale
\gset
\if :stale
\else
    DO $$ BEGIN RAISE EXCEPTION 'Stale principal version accepted'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET authorization_version = authorization_version - 1 WHERE id = :staff1;
UPDATE admin_auth.enrollment_grants SET issued_at = now() - interval '20 minutes', expires_at = now() - interval '1 minute'
    WHERE grant_digest = sha256('fixture-two');
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.redeem_restore_grant(:second,sha256('fixture-two'),sha256('expired grant')) IS NULL AS expired_grant
\gset
\if :expired_grant
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expired grant accepted'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.enrollment_grants SET issued_at = now(), expires_at = now() + interval '10 minutes'
    WHERE grant_digest = sha256('fixture-two');
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.redeem_restore_grant(:first,sha256('fixture-two'),sha256('old case')) IS NULL
   AND admin_redemption.redeem_restore_grant(:second,sha256('fixture-one'),sha256('old grant')) IS NULL
   AND admin_redemption.redeem_restore_grant(:second,sha256('fixture-two'),sha256('fixture-two')) IS NULL AS denied
\gset
\if :denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Accepted invalid grant'; END $$;
\endif
-- Two independent psql sessions race for the same grant. The winner holds its lock until COMMIT.
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_redeemer
\setenv PGDATABASE umnia_admin
\! set -eu; redeem() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT admin_redemption.redeem_restore_grant('f98d8efc-1ed0-43fd-a104-493454a14702',sha256('fixture-two'),sha256('$1')); SELECT pg_sleep(0.3); COMMIT"; }; redeem race_a & pid=$!; redeem race_b && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Parallel redemption failed'; END $$;
\endif
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT count(*) = 1 AS single_winner FROM (VALUES (sha256('race_a')), (sha256('race_b'))) cookies(digest)
    WHERE admin_redemption.recovery_principal(:second,digest) = :staff1
\gset
\if :single_winner
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expected one valid recovery session'; END $$;
\endif
SELECT encode(digest,'hex') AS winning_session FROM (VALUES (sha256('race_a')), (sha256('race_b'))) s(digest)
    WHERE admin_redemption.recovery_principal(:second,digest) = :staff1
\gset
SELECT admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('primary')) = sha256('staff1')
    AS started
\gset
\if :started
\else
    DO $$ BEGIN RAISE EXCEPTION 'Registration did not return the principal handle'; END $$;
\endif
SELECT admin_redemption.begin_registration(:first,decode(:'winning_session','hex'),sha256('wrong case')) IS NULL
   AND admin_redemption.begin_registration(:second,sha256('wrong session'),sha256('wrong bearer')) IS NULL
   AND admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),'short'::bytea) IS NULL
   AND admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('primary')) IS NULL
   AS invalid_options_denied
\gset
\if :invalid_options_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Accepted invalid registration request'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM admin_redemption.bindings WHERE registration_digest=sha256('primary')
                    AND registration_expires_at BETWEEN clock_timestamp() AND clock_timestamp()+interval '5 minutes')
       OR has_function_privilege('umnia_admin','admin_redemption.begin_registration(uuid,bytea,bytea)','EXECUTE')
    THEN RAISE EXCEPTION 'Invalid registration state or privileges'; END IF;
    IF (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_grant_redeemed') <> 1
       OR EXISTS (SELECT FROM admin_auth.sessions)
       OR EXISTS (SELECT FROM admin_auth.principals WHERE status <> 'disabled')
    THEN RAISE EXCEPTION 'Incorrect recovery state or audit'; END IF;
END $$;
UPDATE admin_redemption.bindings SET expires_at = clock_timestamp() - interval '1 second';
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT NOT EXISTS (SELECT FROM (VALUES (sha256('race_a')), (sha256('race_b'))) cookies(digest)
    WHERE admin_redemption.recovery_principal(:second,digest) IS NOT NULL)
    AND admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('expired')) IS NULL AS expired
\gset
\if :expired
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expired recovery session accepted'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_redemption.bindings SET expires_at = clock_timestamp() + interval '1 minute';
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('replacement')) = sha256('staff1') AS replaced
\gset
\if :replaced
\else
    DO $$ BEGIN RAISE EXCEPTION 'Could not replace registration challenge'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM admin_redemption.bindings WHERE registration_digest=sha256('replacement')
                    AND registration_expires_at=expires_at)
       OR EXISTS (SELECT FROM admin_redemption.bindings WHERE registration_digest=sha256('primary'))
    THEN RAISE EXCEPTION 'Challenge replacement or session deadline incorrect'; END IF;
END $$;
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT NOT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('primary'),
    sha256('discarded id'),sha256('discarded key'),0)
    AND NOT admin_redemption.finish_registration(:first,decode(:'winning_session','hex'),sha256('replacement'),
        sha256('discarded id'),sha256('discarded key'),0)
    AND NOT admin_redemption.finish_registration(:second,sha256('wrong session'),sha256('replacement'),
        sha256('discarded id'),sha256('discarded key'),0) AS stale_denied
\gset
\if :stale_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Stale case, session or challenge was accepted'; END $$;
\endif

\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_redemption.bindings SET registration_expires_at = clock_timestamp() - interval '1 second';
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT NOT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('replacement'),
    sha256('discarded id'),sha256('discarded key'),0) AS expired_denied
\gset
\if :expired_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expired registration challenge was accepted'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_redemption.bindings SET registration_expires_at = expires_at;
\connect umnia_admin umnia_admin_redeemer :issuer_host

-- Each transaction uses a different credential but both presentations have the same challenge.
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_redeemer
\setenv PGDATABASE umnia_admin
\setenv FIXTURE_SESSION :winning_session
\! set -eu; finish() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT admin_redemption.finish_registration('f98d8efc-1ed0-43fd-a104-493454a14702',decode('$FIXTURE_SESSION','hex'),sha256('replacement'),sha256('$1'),sha256('primary key'),42); SELECT pg_sleep(0.3); COMMIT"; }; finish finish_a & pid=$!; finish finish_b && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Parallel registration failed'; END $$;
\endif
\setenv FIXTURE_SESSION
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$ BEGIN
    IF (SELECT count(*) FROM admin_auth.credentials WHERE public_key_cose=sha256('primary key')
            AND sign_count=42 AND verified_at IS NULL AND revoked_at IS NULL) <> 1
       OR EXISTS (SELECT FROM admin_redemption.bindings WHERE primary_credential IS NULL OR registration_digest IS NOT NULL)
       OR has_function_privilege('umnia_admin','admin_redemption.finish_registration(uuid,bytea,bytea,bytea,bytea,bigint)','EXECUTE')
    THEN RAISE EXCEPTION 'Incorrect first credential or privileges'; END IF;
END $$;
SELECT encode(primary_credential,'hex') AS registered_id FROM admin_redemption.bindings
\gset
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.begin_proof(:second,decode(:'winning_session','hex'),sha256('early')) IS NULL AS missing_spare
\gset
\if :missing_spare
\else
    DO $$ BEGIN RAISE EXCEPTION 'Proof accepted before both keys were registered'; END $$;
\endif
SELECT admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('spare')) IS NOT NULL AS started
\gset
\if :started
\else
    DO $$ BEGIN RAISE EXCEPTION 'Missing spare challenge'; END $$;
\endif
SELECT NOT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('spare'),
    decode(:'registered_id','hex'),sha256('different key'),0)
    AND NOT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('spare'),
    sha256('different id'),sha256('primary key'),0) AS duplicates_denied
\gset
\if :duplicates_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Duplicate credential ID or public key accepted'; END $$;
\endif
SELECT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('spare'),
    sha256('spare id'),sha256('spare key'),0) AS stored
\gset
\if :stored
\else
    DO $$ BEGIN RAISE EXCEPTION 'Valid spare credential was rejected'; END $$;
\endif
SELECT admin_redemption.begin_registration(:second,decode(:'winning_session','hex'),sha256('third'));
SELECT NOT admin_redemption.finish_registration(:second,decode(:'winning_session','hex'),sha256('third'),
    sha256('third id'),sha256('third key'),0) AS limit_enforced
\gset
\if :limit_enforced
\else
    DO $$ BEGIN RAISE EXCEPTION 'Third credential accepted'; END $$;
\endif
\set session_hash 'decode(' :'winning_session' ', ''hex'')'
\set primary_id 'decode(' :'registered_id' ', ''hex'')'
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('old')) = :primary_id AS first_key
\gset
\if :first_key
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expected primary key'; END $$;
\endif
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('current')) = :primary_id AS replaced_proof
\gset
\if :replaced_proof
\else
    DO $$ BEGIN RAISE EXCEPTION 'Could not replace primary proof challenge'; END $$;
\endif
SELECT EXISTS (SELECT FROM admin_redemption.proof_key(:second,:session_hash,sha256('current'),:primary_id)
               WHERE public_key_cose=sha256('primary key') AND user_handle=sha256('staff1'))
   AND NOT EXISTS (SELECT FROM admin_redemption.proof_key(:second,:session_hash,sha256('old'),:primary_id))
   AND NOT EXISTS (SELECT FROM admin_redemption.proof_key(:first,:session_hash,sha256('current'),:primary_id))
   AND NOT EXISTS (SELECT FROM admin_redemption.proof_key(:second,sha256('other session'),sha256('current'),:primary_id))
   AND NOT EXISTS (SELECT FROM admin_redemption.proof_key(:second,:session_hash,sha256('current'),sha256('spare id')))
   AS proof_binding_ok
\gset
\if :proof_binding_ok
\else
    DO $$ BEGIN RAISE EXCEPTION 'Proof challenge binding or counter check failed'; END $$;
\endif
SELECT NOT admin_redemption.finish_proof(:second,:session_hash,sha256('current'),:primary_id,42) AS bad_counter
\gset
\if :bad_counter
\else
    DO $$ BEGIN RAISE EXCEPTION 'Counter anomaly accepted'; END $$;
\endif
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('expiring')) = :primary_id AS issued_after_anomaly
\gset
\if :issued_after_anomaly
\else
    DO $$ BEGIN RAISE EXCEPTION 'Could not retry primary proof'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
DO $$ BEGIN
    IF NOT EXISTS (SELECT FROM admin_redemption.bindings WHERE proof_expires_at=expires_at)
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_credential_proof' AND outcome='failure') <> 1
       OR has_function_privilege('umnia_admin','admin_redemption.proof_key(uuid,bytea,bytea,bytea)','EXECUTE')
       OR has_function_privilege('umnia_admin_redeemer','admin_redemption.next_proof_credential(uuid)','EXECUTE')
    THEN RAISE EXCEPTION 'Incorrect proof deadline or role privileges'; END IF;
END $$;
UPDATE admin_redemption.bindings SET proof_expires_at=clock_timestamp()-interval '1 second';
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT NOT EXISTS (SELECT FROM admin_redemption.proof_key(:second,:session_hash,sha256('expiring'),:primary_id))
    AND NOT admin_redemption.finish_proof(:second,:session_hash,sha256('expiring'),:primary_id,43) AS expired_proof
\gset
\if :expired_proof
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expired proof accepted'; END $$;
\endif
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('renewed')) = :primary_id AS renewed_proof
\gset
\if :renewed_proof
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expected renewed primary proof'; END $$;
\endif
\setenv PGHOST :issuer_host
\setenv PGUSER umnia_admin_redeemer
\setenv PGDATABASE umnia_admin
\setenv FIXTURE_SESSION :winning_session
\setenv FIXTURE_CREDENTIAL :registered_id
\! set -eu; prove() { psql -XqAt -v ON_ERROR_STOP=1 -c "BEGIN; SELECT admin_redemption.finish_proof('f98d8efc-1ed0-43fd-a104-493454a14702',decode('$FIXTURE_SESSION','hex'),sha256('renewed'),decode('$FIXTURE_CREDENTIAL','hex'),43); SELECT pg_sleep(0.3); COMMIT"; }; prove & pid=$!; prove && wait "$pid"
\if :SHELL_ERROR
    DO $$ BEGIN RAISE EXCEPTION 'Expected exactly one concurrent proof winner'; END $$;
\endif
\setenv FIXTURE_CREDENTIAL
\setenv FIXTURE_SESSION
\setenv PGHOST
\setenv PGUSER
\setenv PGDATABASE
SELECT NOT admin_redemption.finish_proof(:second,:session_hash,sha256('renewed'),:primary_id,44) AS replay_denied
\gset
\if :replay_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Proof replay accepted'; END $$;
\endif
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('spare proof')) = sha256('spare id') AS second_key
\gset
\if :second_key
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expected spare key'; END $$;
\endif
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT NOT admin_recovery.activate_restored_principal(:second,:staff1) AS incomplete_denied
\gset
\if :incomplete_denied
\else
    DO $$ BEGIN RAISE EXCEPTION 'Activated with only one proven key'; END $$;
\endif
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.finish_proof(:second,:session_hash,sha256('spare proof'),sha256('spare id'),0) AS spare_verified
\gset
\if :spare_verified
\else
    DO $$ BEGIN RAISE EXCEPTION 'Valid zero-counter spare proof rejected'; END $$;
\endif
SELECT admin_redemption.begin_proof(:second,:session_hash,sha256('after both')) IS NULL AS finished
\gset
\if :finished
\else
    DO $$ BEGIN RAISE EXCEPTION 'Expected no third proof'; END $$;
\endif
\connect umnia_admin :bootstrap_user :bootstrap_host
CREATE FUNCTION public.fixture_assert(ok boolean, failure text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION '%', failure; END IF;
END $$;
-- Inspect reapproval in its own transaction, then roll it back to exercise activation
-- against the same pair of keys proven through the registration/assertion functions.
CREATE FUNCTION public.fixture_check_reapproval() RETURNS void LANGUAGE plpgsql SECURITY DEFINER
SET search_path = pg_catalog, pg_temp AS $$ BEGIN
    IF EXISTS (SELECT FROM admin_redemption.bindings)
       OR (SELECT count(*) FROM admin_auth.credentials WHERE revoked_at IS NOT NULL AND verified_at IS NOT NULL) <> 2
       OR (SELECT count(*) FROM admin_auth.credentials WHERE public_key_cose=sha256('primary key') AND sign_count=43) <> 1
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_credential_verified') <> 2
       OR (SELECT count(*) FROM admin_auth.audit_events WHERE action='restore_credential_registered') <> 2
       OR EXISTS (SELECT FROM admin_auth.sessions) OR EXISTS (SELECT FROM admin_auth.principals WHERE status <> 'disabled')
    THEN RAISE EXCEPTION 'Reapproval lost history or left credentials active'; END IF;
END $$;
REVOKE ALL ON FUNCTION public.fixture_check_reapproval() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.fixture_check_reapproval() TO umnia_recover_approver;

SELECT public.fixture_assert(
    NOT has_function_privilege('umnia_issue_console','admin_recovery.activate_restored_principal(uuid,uuid)','EXECUTE')
    AND NOT has_function_privilege('umnia_recover_approver','admin_recovery.ready_to_reopen(uuid,uuid)','EXECUTE')
    AND NOT has_function_privilege('umnia_admin_redeemer','admin_recovery.activate_restored_principal(uuid,uuid)','EXECUTE')
    AND NOT has_function_privilege('umnia_admin','admin_recovery.ready_to_reopen(uuid,uuid)','EXECUTE'),
    'Incorrect activation or readiness privileges');
SET SESSION AUTHORIZATION umnia_recover_approver;
DO $$ BEGIN
    BEGIN PERFORM admin_recovery.activate_restored_principal(NULL,NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN;
    END;
    RAISE EXCEPTION 'Unauthenticated operator accepted';
END $$;
RESET SESSION AUTHORIZATION;
SET SESSION AUTHORIZATION umnia_issue_console;
DO $$ BEGIN
    BEGIN PERFORM admin_recovery.ready_to_reopen(NULL,NULL);
    EXCEPTION WHEN insufficient_privilege THEN RETURN;
    END;
    RAISE EXCEPTION 'Unauthenticated issuer accepted';
END $$;
RESET SESSION AUTHORIZATION;

SELECT authorization_version AS old_version FROM admin_auth.principals WHERE id=:staff1
\gset
\connect umnia_admin umnia_recover_approver :issuer_host
BEGIN;
SELECT admin_recovery.approve_restore_grant(:second,:staff1);
SELECT public.fixture_check_reapproval();
SELECT public.fixture_assert(NOT admin_recovery.activate_restored_principal(:second,:staff1),'Reapproved binding accepted');
ROLLBACK;
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Readiness before activation');
\connect umnia_admin :bootstrap_user :bootstrap_host
INSERT INTO admin_auth.credentials(credential_id,principal_id,public_key_cose)
    VALUES (sha256('extra id'),:staff1,sha256('extra key'));
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.activate_restored_principal(:second,:staff1),'Unapproved key accepted');
\connect umnia_admin :bootstrap_user :bootstrap_host
DELETE FROM admin_auth.credentials WHERE credential_id=sha256('extra id');
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.activate_restored_principal(:first,:staff1),'Stale case accepted');
SELECT public.fixture_assert(admin_recovery.activate_restored_principal(:second,:staff1),'Activation failed');
SELECT public.fixture_assert(admin_recovery.activate_restored_principal(:second,:staff1),'Activation retry failed');
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT public.fixture_assert(admin_redemption.recovery_principal(:second,:session_hash) IS NULL,'Bearer survived activation');
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(admin_recovery.ready_to_reopen(:second,:staff1),'Current activation not ready');
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff2),'Disabled principal considered ready');
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:first,:staff1),'Prior case considered ready');
\connect umnia_admin :bootstrap_user :bootstrap_host
SELECT public.fixture_assert(
    (SELECT authorization_version = :old_version + 1 AND status='active' FROM admin_auth.principals WHERE id=:staff1)
    AND (SELECT status='disabled' FROM admin_auth.principals WHERE id=:staff2)
    AND (SELECT count(*)=2 FROM admin_auth.credentials WHERE verified_at IS NOT NULL AND revoked_at IS NULL)
    AND (SELECT count(*)=1 FROM admin_auth.audit_events WHERE action='restore_principal_activated'
        AND operator_identity='umnia_recover_approver' AND correlation_id=:second AND target_principal_id=:staff1)
    AND NOT EXISTS (SELECT FROM admin_auth.sessions), 'Activation changed unrelated access or repeated side effects');
UPDATE admin_auth.principals SET status='active' WHERE id=:staff2;
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Unapproved active principal accepted');
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.principals SET status='disabled' WHERE id=:staff2;
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT admin_recovery.approve_restore_grant(:second,:staff2);
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Live approval accepted');
SELECT admin_recovery.issue_restore_grant(:second,:staff2,sha256('another grant'));
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Live grant accepted');
\connect umnia_admin umnia_admin_redeemer :issuer_host
\set another_session 'sha256(''another session'')'
SELECT admin_redemption.redeem_restore_grant(:second,sha256('another grant'),:another_session);
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Live restricted bearer accepted');
\connect umnia_admin umnia_admin_redeemer :issuer_host
SELECT admin_redemption.begin_registration(:second,:another_session,sha256('reg one'));
SELECT admin_redemption.finish_registration(:second,:another_session,sha256('reg one'),sha256('id1'),sha256('key1'),0);
SELECT admin_redemption.begin_registration(:second,:another_session,sha256('reg two'));
SELECT admin_redemption.finish_registration(:second,:another_session,sha256('reg two'),sha256('id2'),sha256('key2'),0);
SELECT admin_redemption.begin_proof(:second,:another_session,sha256('proof one'));
SELECT admin_redemption.finish_proof(:second,:another_session,sha256('proof one'),sha256('id1'),0);
SELECT admin_redemption.begin_proof(:second,:another_session,sha256('proof two'));
SELECT admin_redemption.finish_proof(:second,:another_session,sha256('proof two'),sha256('id2'),0);
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT public.fixture_assert(admin_recovery.activate_restored_principal(:second,:staff2),'Second activation failed');
\connect umnia_admin umnia_issue_console :issuer_host
BEGIN;
SELECT public.fixture_assert(admin_recovery.ready_to_reopen(:second,:staff2),'Two activations failed readiness');
SELECT public.fixture_assert((SELECT count(*)=3 FROM pg_locks l
    JOIN pg_class c ON c.oid=l.relation JOIN pg_namespace n ON n.oid=c.relnamespace
    WHERE l.pid=pg_backend_pid() AND l.granted AND l.mode='ExclusiveLock' AND n.nspname='admin_auth'
      AND c.relname IN ('principals','credentials','enrollment_grants')), 'Readiness released transaction locks');
COMMIT;
\connect umnia_admin :bootstrap_user :bootstrap_host
UPDATE admin_auth.credentials SET revoked_at=now() WHERE credential_id=sha256('spare id');
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:second,:staff1),'Revoked spare accepted');
\connect umnia_admin umnia_recover_approver :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.activate_restored_principal(:second,:staff1),'Revoked activation retry accepted');
\set third '''f98d8efc-1ed0-43fd-a104-493454a14703'''
SELECT admin_recovery.invalidate_after_restore(:third);
SELECT public.fixture_assert(NOT admin_recovery.activate_restored_principal(:second,:staff1),'Prior activation reused');
\connect umnia_admin umnia_issue_console :issuer_host
SELECT public.fixture_assert(NOT admin_recovery.ready_to_reopen(:third,:staff1),'New restore inherited readiness');
\connect umnia_admin :bootstrap_user :bootstrap_host
ALTER ROLE umnia_admin_redeemer NOLOGIN PASSWORD NULL;
BEGIN;
DROP FUNCTION public.fixture_assert(boolean,text);
DROP FUNCTION public.fixture_check_reapproval();
DROP FUNCTION public.fixture_issue_denied(uuid,uuid,text);
DELETE FROM admin_auth.audit_events WHERE correlation_id IN (:first,:second,:third);
DELETE FROM admin_auth.credentials WHERE principal_id IN (:staff1,:staff2);
DELETE FROM admin_auth.enrollment_grants WHERE principal_id IN (:staff1,:staff2);
DELETE FROM admin_issuance.current_restore WHERE case_id=:third;
DELETE FROM admin_auth.principals WHERE id IN (:staff1,:staff2);
DROP ROLE umnia_issue_console, umnia_recover_approver;
COMMIT;
\unset fixture_password
\setenv PGPASSWORD
