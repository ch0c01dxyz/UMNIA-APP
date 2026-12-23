-- Run on an offline, restored business database after management.sql.
-- The bootstrap operator must see all workspaces and be able to SET ROLE.
\set ON_ERROR_STOP on
BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;
SET LOCAL search_path = pg_catalog, pg_temp;
DO $check$
DECLARE
    business record;
    checked integer := 0;
    outsider uuid := gen_random_uuid();
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname=current_user AND (rolsuper OR rolbypassrls))
        OR NOT EXISTS (SELECT FROM pg_roles WHERE rolname='umnia_business' AND rolcanlogin
            AND NOT (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication))
    THEN RAISE EXCEPTION 'Verify bootstrap and business role privileges'; END IF;

    IF EXISTS (SELECT FROM umnia_management.module_keys) THEN
        RAISE EXCEPTION 'Restored API grants remain. Keep the target offline';
    END IF;
    IF EXISTS (SELECT FROM pg_index WHERE NOT indisvalid)
        OR EXISTS (SELECT FROM pg_constraint WHERE NOT convalidated)
    THEN RAISE EXCEPTION 'Check invalid indexes and unvalidated constraints'; END IF;
    IF EXISTS (SELECT FROM pg_class
        WHERE oid IN ('public.workspaces'::regclass,'public.parties'::regclass,'public.customer_contacts'::regclass)
        AND NOT (relrowsecurity AND relforcerowsecurity))
    THEN RAISE EXCEPTION 'Missing enforced row security on business or customer data'; END IF;

    FOR business IN SELECT id,owner_subject_id FROM public.workspaces LOOP
        SET LOCAL ROLE umnia_business;
        PERFORM set_config('app.current_workspace_id',business.id::text,true);
        PERFORM set_config('app.current_subject_id',business.owner_subject_id::text,true);
        IF app.is_workspace_owner(business.id) IS NOT TRUE
            OR app.has_permission(business.id,business.owner_subject_id,'view_workspace') IS NOT TRUE
            OR NOT EXISTS (SELECT FROM public.workspaces WHERE id=business.id)
            OR EXISTS (SELECT FROM public.workspaces WHERE id<>business.id)
            OR EXISTS (SELECT FROM public.parties WHERE workspace_id<>business.id)
            OR EXISTS (SELECT FROM public.customer_contacts WHERE workspace_id<>business.id)
        THEN RAISE EXCEPTION 'Unexpected owner or tenant visibility'; END IF;

        PERFORM set_config('app.current_subject_id',outsider::text,true);
        IF app.is_member(business.id,outsider) IS NOT FALSE
            OR app.has_permission(business.id,outsider,'view_workspace') IS NOT FALSE
            OR EXISTS (SELECT FROM public.workspaces)
            OR EXISTS (SELECT FROM public.parties)
            OR EXISTS (SELECT FROM public.customer_contacts)
        THEN RAISE EXCEPTION 'Unexpected access for an unrelated subject'; END IF;
        RESET ROLE;
        checked := checked+1;
    END LOOP;
    IF checked=0 THEN RAISE EXCEPTION 'No businesses available for access verification'; END IF;
    RAISE NOTICE 'Verified owner and unrelated access for % businesses. No restored API grants',checked;
END
$check$;
ROLLBACK;
