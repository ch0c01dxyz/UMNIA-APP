-- amount_minor continues to represent the amount paid toward the rental.
-- Excess belongs to the agreed price's customer and currency.
DO $migration$
BEGIN
    IF EXISTS (SELECT 1 FROM schema_migrations WHERE version = '022_payment_overpayment') THEN
        RETURN;
    END IF;

    ALTER TABLE rental_payment_proposals
        ADD COLUMN tendered_minor bigint,
        ADD COLUMN excess_action text,
        ADD CONSTRAINT rental_payment_proposals_split_check CHECK (
            (tendered_minor IS NULL AND excess_action IS NULL)
            OR (tendered_minor IS NOT NULL AND tendered_minor > amount_minor
                AND excess_action IS NOT NULL AND excess_action IN ('change', 'deposit')
                AND (method = 'cash' OR excess_action = 'deposit'))
        );

    ALTER TABLE rental_payments
        ADD COLUMN tendered_minor bigint,
        ADD COLUMN excess_action text,
        ADD CONSTRAINT rental_payments_split_check CHECK (
            (tendered_minor IS NULL AND excess_action IS NULL)
            OR (tendered_minor IS NOT NULL AND tendered_minor > amount_minor
                AND excess_action IS NOT NULL AND excess_action IN ('change', 'deposit')
                AND (method = 'cash' OR excess_action = 'deposit'))
        );

    -- Preserve the owner, actor and payload policies. Require the recorded
    -- allocation to match the proposal the owner approved, including legacy nulls.
    CREATE POLICY rental_payments_match_overpayment ON rental_payments AS RESTRICTIVE FOR INSERT
        WITH CHECK (EXISTS (
            SELECT 1 FROM rental_payment_proposals p
             WHERE p.workspace_id = rental_payments.workspace_id AND p.id = rental_payments.proposal_id
               AND p.tendered_minor IS NOT DISTINCT FROM rental_payments.tendered_minor
               AND p.excess_action IS NOT DISTINCT FROM rental_payments.excess_action
        ));

    INSERT INTO schema_migrations(version) VALUES ('022_payment_overpayment');
END
$migration$;
