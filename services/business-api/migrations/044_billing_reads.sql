-- Keep tenant equality per row. Membership and permission depend only on
-- the current tenant and actor within each statement (same pattern as 042).
DO $billing$
DECLARE rel text;
BEGIN
    FOREACH rel IN ARRAY ARRAY['rental_agreed_prices','rental_custody','rental_payments',
                              'rental_payment_proposals','rental_payment_reversals']
    LOOP
        EXECUTE format($policy$
            ALTER POLICY %I ON public.%I USING (
                workspace_id = nullif(current_setting('app.current_workspace_id',true),'')::uuid
                AND (SELECT app.is_member(nullif(current_setting('app.current_workspace_id',true),'')::uuid,
                                          nullif(current_setting('app.current_subject_id',true),'')::uuid))
                AND (SELECT app.has_permission(nullif(current_setting('app.current_workspace_id',true),'')::uuid,
                                               nullif(current_setting('app.current_subject_id',true),'')::uuid,'view_workspace'))
            )$policy$,rel||'_select',rel);
    END LOOP;
END $billing$;
INSERT INTO schema_migrations(version) VALUES ('044_billing_reads') ON CONFLICT DO NOTHING;
