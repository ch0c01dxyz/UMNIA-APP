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
    IF has_database_privilege('umnia_admin', current_database(), 'CREATE,TEMP')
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
