-- The scheduled backup uses its own login and inherits only the reader group.
BEGIN;
CREATE ROLE umnia_ci_backup_reader LOGIN;
GRANT umnia_backup_policy_reader TO umnia_ci_backup_reader;
SET SESSION AUTHORIZATION umnia_ci_backup_reader;
DO $$ BEGIN
    IF NOT has_database_privilege(current_user,current_database(),'CONNECT')
       OR has_database_privilege(current_user,current_database(),'CREATE,TEMP')
       OR has_schema_privilege(current_user,'admin_backup_policy','CREATE')
       OR has_schema_privilege(current_user,'admin_signin','USAGE')
       OR has_schema_privilege(current_user,'admin_auth','USAGE')
       OR EXISTS (SELECT FROM pg_class c WHERE c.relnamespace='admin_signin'::regnamespace
            AND c.relname='backup_retention' AND has_table_privilege(current_user,c.oid,'SELECT,UPDATE'))
       OR EXISTS (SELECT FROM pg_proc p WHERE p.pronamespace='admin_signin'::regnamespace
            AND has_function_privilege(current_user,p.oid,'EXECUTE'))
       OR admin_backup_policy.retention_days() IS DISTINCT FROM 7 THEN
        RAISE EXCEPTION 'Unexpected backup reader access';
    END IF;
END $$;
RESET SESSION AUTHORIZATION;
UPDATE admin_signin.backup_retention SET days=90 WHERE singleton;
SET SESSION AUTHORIZATION umnia_ci_backup_reader;
DO $$ BEGIN
    IF admin_backup_policy.retention_days() IS DISTINCT FROM 90 THEN
        RAISE EXCEPTION 'Backup reader did not observe policy update';
    END IF;
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK;
