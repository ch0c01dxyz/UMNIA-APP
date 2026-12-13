-- Both deployment paths run this file with psql -X -1 -v ON_ERROR_STOP=1.
SET LOCAL search_path = pg_catalog, pg_temp;
SELECT pg_advisory_xact_lock(hashtextextended('umnia_admin:auth-schema', 0));

DO $preflight$
BEGIN
    IF current_database() <> 'umnia_admin' OR NOT EXISTS (
        SELECT FROM pg_roles WHERE rolname = current_user AND rolsuper
    ) THEN
        RAISE EXCEPTION 'Run this migration as the Admin database bootstrap role in umnia_admin';
    END IF;

    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'umnia_admin_migrator') THEN
        CREATE ROLE umnia_admin_migrator NOLOGIN;
    ELSIF NOT EXISTS (
        SELECT FROM pg_database d JOIN pg_namespace n ON n.nspowner = d.datdba
        WHERE d.datname = current_database() AND n.nspname = 'admin_auth'
          AND d.datdba = 'umnia_admin_migrator'::regrole
          AND obj_description(n.oid, 'pg_namespace') LIKE 'umnia-admin-auth-v1:%'
    ) THEN
        RAISE EXCEPTION 'Unrecognized existing Admin migration role; refusing ownership transfer';
    END IF;

    IF NOT EXISTS (
        SELECT FROM pg_roles WHERE rolname = 'umnia_admin' AND rolcanlogin
    ) OR EXISTS (
        SELECT FROM pg_roles WHERE rolname IN ('umnia_admin', 'umnia_admin_migrator')
        AND (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication
             OR (rolname = 'umnia_admin_migrator' AND rolcanlogin))
    ) OR EXISTS (
        SELECT FROM pg_auth_members
        WHERE member IN ('umnia_admin'::regrole, 'umnia_admin_migrator'::regrole)
           OR roleid IN ('umnia_admin'::regrole, 'umnia_admin_migrator'::regrole)
    ) THEN
        RAISE EXCEPTION 'Unexpected Admin runtime or migration role privileges or memberships';
    END IF;

    IF EXISTS (
        SELECT FROM pg_namespace WHERE nspname = 'admin_auth'
        AND nspowner <> 'umnia_admin_migrator'::regrole
    ) OR EXISTS (
        SELECT FROM pg_database WHERE datname = current_database()
        AND datdba NOT IN ('umnia_admin'::regrole, 'umnia_admin_migrator'::regrole, current_user::regrole)
    ) THEN
        RAISE EXCEPTION 'Unexpected owner for the Admin database or authentication schema';
    END IF;
END;
$preflight$;

ALTER DATABASE umnia_admin OWNER TO umnia_admin_migrator;
REVOKE ALL ON DATABASE umnia_admin FROM PUBLIC, umnia_admin;
GRANT CONNECT ON DATABASE umnia_admin TO umnia_admin;
REVOKE CREATE ON SCHEMA public FROM PUBLIC, umnia_admin;

SET LOCAL ROLE umnia_admin_migrator;
SELECT to_regnamespace('admin_auth') IS NULL AS install_admin_auth
\gset
\if :install_admin_auth
CREATE SCHEMA admin_auth;

CREATE TABLE admin_auth.principals (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_handle bytea UNIQUE NOT NULL CHECK (octet_length(user_handle) = 32),
    display_label text NOT NULL CHECK (length(trim(display_label)) > 0),
    platform_role text NOT NULL CHECK (platform_role = 'PLATFORM_OWNER'),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'disabled')),
    authorization_version bigint NOT NULL DEFAULT 1 CHECK (authorization_version > 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE admin_auth.credentials (
    credential_id bytea PRIMARY KEY CHECK (octet_length(credential_id) BETWEEN 1 AND 1023),
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    public_key_cose bytea NOT NULL CHECK (octet_length(public_key_cose) > 0),
    sign_count bigint NOT NULL DEFAULT 0 CHECK (sign_count BETWEEN 0 AND 4294967295),
    registered_at timestamptz NOT NULL DEFAULT now(),
    verified_at timestamptz,
    revoked_at timestamptz
);

CREATE TABLE admin_auth.enrollment_grants (
    grant_digest bytea PRIMARY KEY CHECK (octet_length(grant_digest) = 32),
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    purpose text NOT NULL CHECK (purpose IN ('enroll', 'recover')),
    issued_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > issued_at),
    consumed_at timestamptz,
    revoked_at timestamptz
);

CREATE TABLE admin_auth.challenges (
    challenge_digest bytea PRIMARY KEY CHECK (octet_length(challenge_digest) = 32),
    browser_binding_digest bytea NOT NULL CHECK (octet_length(browser_binding_digest) = 32),
    purpose text NOT NULL CHECK (purpose IN ('register', 'verify_enrollment', 'login')),
    principal_id uuid REFERENCES admin_auth.principals(id),
    expected_origin text NOT NULL CHECK (length(expected_origin) > 0),
    issued_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL CHECK (expires_at > issued_at),
    consumed_at timestamptz,
    CHECK (purpose = 'login' OR principal_id IS NOT NULL)
);

CREATE TABLE admin_auth.sessions (
    session_digest bytea PRIMARY KEY CHECK (octet_length(session_digest) = 32),
    principal_id uuid NOT NULL REFERENCES admin_auth.principals(id),
    authorization_version bigint NOT NULL CHECK (authorization_version > 0),
    issued_at timestamptz NOT NULL DEFAULT now(),
    idle_expires_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (issued_at < idle_expires_at AND idle_expires_at <= expires_at)
);

CREATE TABLE admin_auth.audit_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    actor_principal_id uuid REFERENCES admin_auth.principals(id),
    operator_identity text,
    target_principal_id uuid REFERENCES admin_auth.principals(id),
    action text NOT NULL CHECK (length(trim(action)) > 0),
    outcome text NOT NULL CHECK (outcome IN ('success', 'failure')),
    correlation_id uuid NOT NULL,
    reason text
);
\endif

-- Fail the whole transaction on partial installations or inherited ACL drift.
DO $verify$
DECLARE
    rel name;
    rel_oid oid;
BEGIN
    IF EXISTS (
        SELECT FROM pg_database d, LATERAL aclexplode(d.datacl) a
        WHERE d.datname = current_database() AND a.grantee <> d.datdba
          AND ((a.grantee <> 'umnia_admin'::regrole AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_provision'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_enrollment'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-enrollment-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_recovery'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_recovery'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-recovery-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_issuance'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_grant_issuer'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-issuance-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_redemption'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_redeemer'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-redemption-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_initial'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_initial_redeemer'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-initial-redemption-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_signin'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_signin'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-admin-signin-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_account_recovery'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_admin_account_redeemer'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-targeted-recovery-v1'
          ) AND NOT EXISTS (
              SELECT FROM pg_roles r JOIN pg_namespace n ON n.nspname = 'admin_backup_policy'
              WHERE r.oid = a.grantee AND r.rolname = 'umnia_backup_policy_reader'
                AND n.nspowner = 'umnia_admin_migrator'::regrole
                AND obj_description(n.oid, 'pg_namespace') = 'umnia-backup-policy-reader-v1'
          )) OR a.privilege_type <> 'CONNECT' OR a.is_grantable)
    ) OR has_database_privilege('umnia_admin', current_database(), 'CREATE,TEMP')
       OR has_schema_privilege('umnia_admin', 'public', 'CREATE')
       OR EXISTS (
           SELECT FROM pg_namespace n, LATERAL aclexplode(n.nspacl) a
           WHERE n.nspname = 'admin_auth' AND a.grantee <> n.nspowner
       ) THEN
        RAISE EXCEPTION 'Unexpected Admin database or schema privileges';
    END IF;
    FOREACH rel IN ARRAY ARRAY['principals', 'credentials', 'enrollment_grants',
                               'challenges', 'sessions', 'audit_events'] LOOP
        SELECT c.oid INTO rel_oid FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE n.nspname = 'admin_auth' AND c.relname = rel AND c.relkind = 'r'
          AND c.relowner = 'umnia_admin_migrator'::regrole;
        IF rel_oid IS NULL OR EXISTS (
            SELECT FROM pg_class c, LATERAL aclexplode(c.relacl) a
            WHERE c.oid = rel_oid AND a.grantee <> c.relowner
        ) OR EXISTS (
            SELECT FROM pg_attribute col, LATERAL aclexplode(col.attacl) a
            WHERE col.attrelid = rel_oid AND a.grantee <> 'umnia_admin_migrator'::regrole
        ) THEN
            RAISE EXCEPTION 'Missing, unexpected owner or unexpected privileges for admin_auth.%', rel;
        END IF;
    END LOOP;
END;
$verify$;

-- The bootstrap creates these definitions in one transaction. On replay,
-- check the same columns, defaults and constraints without rewriting any row.
WITH definitions AS (
    SELECT c.relname, 'column' AS kind, a.attname AS name,
           jsonb_build_array(format_type(a.atttypid, a.atttypmod), a.attnotnull,
                             pg_get_expr(d.adbin, d.adrelid)) AS definition
    FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid
    LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
    WHERE c.relnamespace = 'admin_auth'::regnamespace AND c.relkind = 'r'
      AND a.attnum > 0 AND NOT a.attisdropped
    UNION ALL
    SELECT c.relname, 'constraint', k.conname,
           jsonb_build_array(pg_get_constraintdef(k.oid), k.convalidated)
    FROM pg_class c JOIN pg_constraint k ON k.conrelid = c.oid
    WHERE c.relnamespace = 'admin_auth'::regnamespace AND c.relkind = 'r'
)
SELECT 'umnia-admin-auth-v1:' || md5(jsonb_agg(jsonb_build_array(relname, kind, name, definition)
       ORDER BY relname COLLATE "C", kind COLLATE "C", name COLLATE "C")::text) AS schema_marker
FROM definitions
\gset
\if :install_admin_auth
COMMENT ON SCHEMA admin_auth IS :'schema_marker';
\else
SELECT obj_description('admin_auth'::regnamespace, 'pg_namespace') = :'schema_marker' AS matches_definition
\gset
\if :matches_definition
\else
DO $$ BEGIN RAISE EXCEPTION 'Admin authentication schema definition has changed'; END $$;
\endif
\endif
