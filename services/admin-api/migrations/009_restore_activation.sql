RESET ROLE;
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));
SET LOCAL ROLE umnia_admin_migrator;

SELECT to_regprocedure('admin_recovery.activate_restored_principal(uuid,uuid)') IS NULL AS install_activation
\gset
\if :install_activation
CREATE TABLE admin_issuance.activations (
    principal_id uuid PRIMARY KEY REFERENCES admin_auth.principals(id),
    case_id uuid NOT NULL REFERENCES admin_issuance.current_restore(case_id) ON DELETE CASCADE,
    authorization_version bigint NOT NULL,
    primary_credential bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    spare_credential bytea NOT NULL REFERENCES admin_auth.credentials(credential_id),
    CHECK (primary_credential <> spare_credential)
);
\endif

CREATE OR REPLACE FUNCTION admin_issuance.lock_activation(role_name regrole, login_prefix text, peer_login text)
RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF coalesce(SYSTEM_USER, '') NOT IN ('peer:' || peer_login, 'scram-sha-256:' || session_user)
       OR NOT EXISTS (
        SELECT FROM pg_roles r JOIN pg_auth_members m ON m.member = r.oid
        WHERE r.rolname = session_user AND r.rolname ~ ('^' || login_prefix || '[a-z0-9_]+$')
          AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
          AND m.roleid = role_name AND NOT m.admin_option
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.member = r.oid AND x.roleid <> m.roleid)
          AND NOT EXISTS (SELECT FROM pg_auth_members x WHERE x.roleid = r.oid)
    ) THEN RAISE EXCEPTION 'Dedicated authenticated operator connection required' USING ERRCODE = '42501'; END IF;
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'Recovery requires READ COMMITTED isolation';
    END IF;
    -- Same leading locks/order as invalidate_after_restore. Also exclude newly inserted
    -- principals/keys while the host console holds its readiness transaction open.
    LOCK TABLE admin_auth.principals, admin_auth.credentials, admin_auth.enrollment_grants IN EXCLUSIVE MODE;
END $$;
REVOKE ALL ON FUNCTION admin_issuance.lock_activation(regrole,text,text) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_issuance.verified_pair(principal uuid, primary_key bytea, spare_key bytea)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT count(*) = 2 AND count(*) FILTER (WHERE c.credential_id IN ($2,$3) AND c.verified_at IS NOT NULL) = 2
        AND count(DISTINCT c.public_key_cose) = 2
    FROM admin_auth.credentials c WHERE c.principal_id = $1 AND c.revoked_at IS NULL
$$;
REVOKE ALL ON FUNCTION admin_issuance.verified_pair(uuid,bytea,bytea) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_issuance.current_activation(case_id uuid, principal uuid)
RETURNS boolean LANGUAGE sql STABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT EXISTS (SELECT FROM admin_issuance.activations a
        JOIN admin_issuance.current_restore r ON r.case_id = a.case_id
        JOIN admin_auth.principals p ON p.id = a.principal_id
        WHERE a.case_id = $1 AND p.id = $2 AND p.status = 'active'
          AND p.authorization_version = a.authorization_version
          AND admin_issuance.verified_pair(p.id, a.primary_credential, a.spare_credential))
$$;
REVOKE ALL ON FUNCTION admin_issuance.current_activation(uuid,uuid) FROM PUBLIC;

CREATE OR REPLACE FUNCTION admin_recovery.activate_restored_principal(case_id uuid, principal uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    binding admin_redemption.bindings%ROWTYPE;
BEGIN
    PERFORM admin_issuance.lock_activation('umnia_admin_recovery', 'umnia_recover_', session_user);
    IF admin_issuance.current_activation($1,$2) THEN RETURN true; END IF;

    SELECT b.* INTO binding FROM admin_redemption.bindings b
        JOIN admin_auth.principals p ON p.id = b.principal_id
        JOIN admin_issuance.current_restore r ON r.case_id = b.case_id
        JOIN admin_auth.enrollment_grants g ON g.grant_digest = b.grant_digest AND g.principal_id = p.id
        WHERE b.case_id = $1 AND b.principal_id = $2 AND p.status = 'disabled'
          AND p.authorization_version = b.authorization_version
          AND b.session_digest IS NOT NULL AND b.expires_at > clock_timestamp()
          AND g.purpose = 'recover' AND g.consumed_at IS NOT NULL AND g.revoked_at IS NULL
          AND admin_issuance.verified_pair(p.id, b.primary_credential, b.spare_credential);
    IF NOT FOUND THEN RETURN false; END IF;

    -- Transfer ownership of the proven pair before the normal binding-delete trigger runs.
    UPDATE admin_redemption.bindings SET primary_credential = NULL, spare_credential = NULL WHERE principal_id = $2;
    DELETE FROM admin_redemption.bindings WHERE principal_id = $2;
    UPDATE admin_auth.principals SET status = 'active', authorization_version = authorization_version + 1 WHERE id = $2;
    INSERT INTO admin_issuance.activations(principal_id, case_id, authorization_version, primary_credential, spare_credential)
        VALUES ($2,$1,binding.authorization_version + 1,binding.primary_credential,binding.spare_credential);
    INSERT INTO admin_auth.audit_events(operator_identity,target_principal_id,action,outcome,correlation_id)
        VALUES (session_user,$2,'restore_principal_activated','success',$1);
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION admin_recovery.activate_restored_principal(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.activate_restored_principal(uuid,uuid) TO umnia_admin_recovery;

CREATE OR REPLACE FUNCTION admin_recovery.ready_to_reopen(case_id uuid, principal uuid)
RETURNS boolean LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    PERFORM admin_issuance.lock_activation('umnia_admin_grant_issuer', 'umnia_issue_', 'root');
    RETURN admin_issuance.current_activation($1,$2)
        AND NOT EXISTS (SELECT FROM admin_auth.principals p WHERE p.status <> 'disabled'
            AND NOT admin_issuance.current_activation($1,p.id))
        AND NOT EXISTS (SELECT FROM admin_issuance.approvals WHERE expires_at > clock_timestamp())
        AND NOT EXISTS (SELECT FROM admin_auth.enrollment_grants WHERE consumed_at IS NULL
            AND revoked_at IS NULL AND expires_at > clock_timestamp())
        AND NOT EXISTS (SELECT FROM admin_redemption.bindings WHERE session_digest IS NOT NULL
            AND expires_at > clock_timestamp());
END $$;
REVOKE ALL ON FUNCTION admin_recovery.ready_to_reopen(uuid,uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION admin_recovery.ready_to_reopen(uuid,uuid) TO umnia_admin_grant_issuer;

DO $verify$
DECLARE
    owner_id oid := 'umnia_admin_migrator'::regrole;
    tbl regclass := 'admin_issuance.activations'::regclass;
    fn record;
BEGIN
    IF NOT EXISTS (SELECT FROM pg_class WHERE oid=tbl AND relkind='r' AND relowner=owner_id)
       OR EXISTS (SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a WHERE c.oid=tbl AND a.grantee<>owner_id)
       OR EXISTS (SELECT FROM pg_attribute c, LATERAL aclexplode(c.attacl) a WHERE c.attrelid=tbl AND a.grantee<>owner_id)
    THEN RAISE EXCEPTION 'Unexpected activation table owner or privileges'; END IF;
    FOR fn IN SELECT * FROM (VALUES
        ('admin_issuance.lock_activation(regrole,text,text)'::regprocedure, 0::oid),
        ('admin_issuance.verified_pair(uuid,bytea,bytea)'::regprocedure, 0::oid),
        ('admin_issuance.current_activation(uuid,uuid)'::regprocedure, 0::oid),
        ('admin_recovery.activate_restored_principal(uuid,uuid)'::regprocedure, 'umnia_admin_recovery'::regrole::oid),
        ('admin_recovery.ready_to_reopen(uuid,uuid)'::regprocedure, 'umnia_admin_grant_issuer'::regrole::oid)
    ) v(proc, allowed) LOOP
        IF NOT EXISTS (SELECT FROM pg_proc WHERE oid=fn.proc AND proowner=owner_id)
           OR EXISTS (SELECT FROM pg_proc p, LATERAL aclexplode(coalesce(p.proacl,acldefault('f',p.proowner))) a
                      WHERE p.oid=fn.proc AND a.grantee<>owner_id AND (a.grantee<>fn.allowed OR a.grantee=0 OR a.is_grantable))
        THEN RAISE EXCEPTION 'Unexpected activation function owner or privileges'; END IF;
    END LOOP;
END $verify$;
