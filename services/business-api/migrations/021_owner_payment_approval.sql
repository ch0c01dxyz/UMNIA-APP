-- Only new postings require the current workspace owner. Existing facts retain their approvers.
DO $migration$
BEGIN
    IF EXISTS (SELECT 1 FROM schema_migrations WHERE version = '021_owner_payment_approval') THEN
        RETURN;
    END IF;

    ALTER TABLE rental_payments DROP CONSTRAINT rental_payments_check;
    ALTER TABLE rental_payment_reversals DROP CONSTRAINT rental_payment_reversals_check;

    -- Keep the original actor and proposal checks. Lock the owner row through commit.
    CREATE POLICY rental_payments_owner_approval ON rental_payments AS RESTRICTIVE FOR INSERT
        WITH CHECK (EXISTS (
            SELECT 1 FROM public.workspaces w
            WHERE w.id = rental_payments.workspace_id AND w.owner_subject_id = rental_payments.approved_by
            FOR SHARE OF w
        ));
    CREATE POLICY rental_reversals_owner_approval ON rental_payment_reversals AS RESTRICTIVE FOR INSERT
        WITH CHECK (EXISTS (
            SELECT 1 FROM public.workspaces w
            WHERE w.id = rental_payment_reversals.workspace_id AND w.owner_subject_id = rental_payment_reversals.approved_by
            FOR SHARE OF w
        ));

    INSERT INTO schema_migrations(version) VALUES ('021_owner_payment_approval');
END
$migration$;
