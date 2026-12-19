ALTER TABLE rental_payment_proposals DROP CONSTRAINT IF EXISTS rental_payment_proposals_method_check,
    ADD CONSTRAINT rental_payment_proposals_method_check CHECK (
        method IN ('cash','transfer') OR
        (method='deposit' AND currency='IDR' AND tendered_minor IS NULL AND excess_action IS NULL));
ALTER TABLE rental_payments DROP CONSTRAINT IF EXISTS rental_payments_method_check,
    ADD CONSTRAINT rental_payments_method_check CHECK (
        method IN ('cash','transfer') OR
        (method='deposit' AND currency='IDR' AND tendered_minor IS NULL AND excess_action IS NULL));

CREATE INDEX IF NOT EXISTS rental_deposit_spending ON rental_payments(workspace_id,rental_agreed_price_id)
    WHERE method='deposit';

-- Balance and history share the same immutable sources. Include both sides of reversals.
CREATE OR REPLACE VIEW customer_deposit_movements WITH (security_invoker=true) AS
    SELECT f.workspace_id,f.customer_id,f.currency,p.rental_contract_id,
        CASE WHEN p.method='deposit' THEN -p.amount_minor ELSE p.tendered_minor-p.amount_minor END * event.sign AS delta_minor,
        event.kind,event.at_time,event.id AS event_id,NULL::text AS reason
    FROM rental_payments p JOIN rental_agreed_prices f ON f.workspace_id=p.workspace_id AND f.id=p.rental_agreed_price_id
    LEFT JOIN rental_payment_reversals r ON r.workspace_id=p.workspace_id AND r.payment_id=p.id
    CROSS JOIN LATERAL (VALUES
        (1,CASE WHEN p.method='deposit' THEN 'payment' ELSE 'excess' END,p.approved_at,p.id),
        (-1,CASE WHEN p.method='deposit' THEN 'payment_reversed' ELSE 'excess_reversed' END,r.approved_at,r.id)
    ) event(sign,kind,at_time,id)
    WHERE (p.method='deposit' OR p.excess_action='deposit') AND event.id IS NOT NULL
    UNION ALL
    SELECT x.workspace_id,x.customer_id,x.currency,x.replacement_draft,x.deposit_minor,
           'exchange',e.recorded_at,e.replacement_draft,NULL
    FROM rental_exchange_amounts x JOIN rental_exchanges e USING(workspace_id,replacement_draft)
    WHERE x.deposit_minor>0 AND NOT EXISTS (SELECT FROM rental_bill_credits c
        WHERE c.workspace_id=e.workspace_id AND c.kind='exchange' AND c.source_draft=e.original_draft)
    UNION ALL
    SELECT c.workspace_id,f.customer_id,f.currency,c.rental_contract_id,c.deposit_minor,
           c.kind,c.recorded_at,c.source_draft,NULL
    FROM rental_bill_credits c JOIN rental_agreed_prices f USING(workspace_id,rental_contract_id)
    WHERE c.deposit_minor>0
    UNION ALL
    SELECT workspace_id,customer_id,'IDR',NULL,delta_minor,'adjustment',recorded_at,id,reason
    FROM customer_deposit_adjustments;
GRANT SELECT ON rental_exchange_amounts TO umnia_workspace_archive;
GRANT SELECT ON customer_deposit_movements TO umnia_business,umnia_workspace_archive;

CREATE OR REPLACE FUNCTION app.customer_deposit_balance(ws uuid, customer uuid, denomination text) RETURNS numeric
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT coalesce(sum(delta_minor),0) FROM customer_deposit_movements
    WHERE workspace_id=ws AND customer_id=customer AND currency=denomination
$$;

CREATE OR REPLACE FUNCTION app.check_deposit_payment() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
BEGIN
    PERFORM app.lock_component_workspace(NEW.workspace_id);
    IF NOT EXISTS (
        SELECT FROM rental_agreed_prices f
        WHERE f.workspace_id=NEW.workspace_id AND f.id=NEW.rental_agreed_price_id
          AND f.rental_contract_id=NEW.rental_contract_id AND f.currency='IDR'
          AND app.customer_deposit_balance(f.workspace_id,f.customer_id,f.currency)>=NEW.amount_minor
    ) THEN
        RAISE EXCEPTION USING ERRCODE='23514', CONSTRAINT='customer_deposit_nonnegative', MESSAGE='Insufficient customer deposit';
    END IF;
    RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION app.check_deposit_payment() FROM PUBLIC;
CREATE OR REPLACE TRIGGER deposit_payment BEFORE INSERT ON rental_payments
    FOR EACH ROW WHEN (current_user='umnia_business' AND NEW.method='deposit') EXECUTE FUNCTION app.check_deposit_payment();
INSERT INTO schema_migrations(version) VALUES ('038_deposit_payments') ON CONFLICT DO NOTHING;
