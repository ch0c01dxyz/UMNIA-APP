CREATE TABLE IF NOT EXISTS customer_deposit_adjustments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL,
    customer_id uuid NOT NULL,
    request_key uuid NOT NULL,
    delta_minor bigint NOT NULL CHECK (delta_minor <> 0),
    reason text NOT NULL CHECK (reason ~ '\S' AND char_length(reason) <= 300),
    balance_after numeric NOT NULL CHECK (balance_after >= 0),
    recorded_by uuid NOT NULL REFERENCES identity_subjects(id),
    recorded_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id, request_key),
    FOREIGN KEY(workspace_id,customer_id) REFERENCES parties(workspace_id,id)
);
CREATE INDEX IF NOT EXISTS deposit_adjustments_customer ON customer_deposit_adjustments(workspace_id,customer_id);
CREATE INDEX IF NOT EXISTS deposit_customer_facts ON rental_agreed_prices(workspace_id,customer_id,currency);
CREATE INDEX IF NOT EXISTS deposit_customer_payments ON rental_payments(workspace_id,rental_agreed_price_id) WHERE excess_action='deposit';
CREATE INDEX IF NOT EXISTS customer_list_page ON parties(workspace_id,created_at,id);

ALTER TABLE customer_deposit_adjustments ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_deposit_adjustments FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS deposit_adjustment_read ON customer_deposit_adjustments;
CREATE POLICY deposit_adjustment_read ON customer_deposit_adjustments FOR SELECT TO umnia_business
    USING (app.component_permission(workspace_id,'view_workspace'));

CREATE OR REPLACE FUNCTION app.can_adjust_deposit(ws uuid) RETURNS boolean
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT app.component_permission(ws,'manage_business_data') AND app.component_permission(ws,'view_workspace')
       AND EXISTS (SELECT FROM workspaces WHERE id=ws AND owner_subject_id=nullif(current_setting('app.current_subject_id',true),'')::uuid)
       AND EXISTS (SELECT FROM module_installations JOIN module_entitlements USING(workspace_id,module_id,version)
                   JOIN module_registry USING(module_id,version) WHERE workspace_id=ws AND module_id='finance.basic' AND status='active' AND version='0.1.0')
$$;
DROP POLICY IF EXISTS deposit_adjustment_write ON customer_deposit_adjustments;
CREATE POLICY deposit_adjustment_write ON customer_deposit_adjustments FOR INSERT TO umnia_business
    WITH CHECK(app.can_adjust_deposit(workspace_id) AND recorded_by=nullif(current_setting('app.current_subject_id',true),'')::uuid);
GRANT SELECT, INSERT(workspace_id,customer_id,request_key,delta_minor,reason,recorded_by)
    ON customer_deposit_adjustments TO umnia_business;

CREATE OR REPLACE FUNCTION app.customer_deposit_balance(ws uuid, customer uuid, denomination text) RETURNS numeric
LANGUAGE sql STABLE SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
    SELECT COALESCE((SELECT sum(p.tendered_minor::numeric-p.amount_minor)
        FROM rental_agreed_prices f JOIN rental_payments p ON p.workspace_id=f.workspace_id AND p.rental_agreed_price_id=f.id
        WHERE f.workspace_id=ws AND f.customer_id=customer AND f.currency=denomination AND p.excess_action='deposit'
          AND NOT EXISTS (SELECT FROM rental_payment_reversals r WHERE r.workspace_id=ws AND r.payment_id=p.id)),0)
       + COALESCE((SELECT sum(deposit_minor) FROM rental_exchange_amounts
                   WHERE workspace_id=ws AND customer_id=customer AND currency=denomination),0)
       + COALESCE((SELECT sum(delta_minor) FROM customer_deposit_adjustments
                   WHERE workspace_id=ws AND customer_id=customer AND denomination='IDR'),0)
$$;
REVOKE ALL ON FUNCTION app.can_adjust_deposit(uuid), app.customer_deposit_balance(uuid,uuid,text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app.can_adjust_deposit(uuid), app.customer_deposit_balance(uuid,uuid,text) TO umnia_business;

-- Payment writes and adjustments serialize on the same workspace row.
CREATE OR REPLACE FUNCTION app.guard_deposit_balance() RETURNS trigger
LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public,pg_temp AS $$
DECLARE balance numeric; customer uuid; difference numeric; denomination text;
BEGIN
    IF TG_TABLE_NAME='customer_deposit_adjustments' THEN
        customer:=NEW.customer_id; difference:=NEW.delta_minor; denomination:='IDR';
    ELSE
        SELECT f.customer_id,p.amount_minor::numeric-p.tendered_minor,f.currency INTO customer,difference,denomination
        FROM rental_payments p JOIN rental_agreed_prices f ON f.workspace_id=p.workspace_id AND f.id=p.rental_agreed_price_id
        WHERE p.workspace_id=NEW.workspace_id AND p.id=NEW.payment_id AND p.excess_action='deposit';
        IF NOT FOUND THEN RETURN NEW; END IF;
    END IF;
    PERFORM id FROM workspaces WHERE id=NEW.workspace_id FOR UPDATE;
    balance:=app.customer_deposit_balance(NEW.workspace_id,customer,denomination)+difference;
    IF balance < 0 THEN
        RAISE EXCEPTION USING ERRCODE='23514', CONSTRAINT='customer_deposit_nonnegative', MESSAGE='Insufficient customer deposit';
    END IF;
    IF TG_TABLE_NAME='customer_deposit_adjustments' THEN NEW.balance_after:=balance; END IF;
    RETURN NEW;
END;
$$;
REVOKE ALL ON FUNCTION app.guard_deposit_balance() FROM PUBLIC;
CREATE OR REPLACE TRIGGER check_customer_deposit BEFORE INSERT ON customer_deposit_adjustments
    FOR EACH ROW EXECUTE FUNCTION app.guard_deposit_balance();
CREATE OR REPLACE TRIGGER check_customer_deposit_reversal BEFORE INSERT ON rental_payment_reversals
    FOR EACH ROW EXECUTE FUNCTION app.guard_deposit_balance();
INSERT INTO schema_migrations(version) VALUES ('026_customer_deposit_adjustments') ON CONFLICT DO NOTHING;
