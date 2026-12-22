-- Disposable migrated business database only. Run after management.sql as bootstrap.
\set ON_ERROR_STOP on
BEGIN;
CREATE ROLE umnia_broker_qa LOGIN;
GRANT umnia_management TO umnia_broker_qa;
SELECT gen_random_uuid() AS subject, gen_random_uuid() AS ws, gen_random_uuid() AS item,
    gen_random_uuid() AS actor \gset
INSERT INTO identity_subjects(id,email,password_hash) VALUES(:'subject','subject@qa.invalid','unused');
INSERT INTO identity_subjects(email,password_hash) SELECT n||'@page.invalid','unused' FROM generate_series(1,11) n;
INSERT INTO sessions(subject_id,token_hash,expires_at) VALUES(:'subject','first',now()+interval '1 hour');
INSERT INTO workspaces(id,name,owner_subject_id) VALUES(:'ws','Management QA',:'subject');
INSERT INTO workspace_memberships(workspace_id,subject_id,status) VALUES(:'ws',:'subject','active');
INSERT INTO membership_roles VALUES(:'ws',:'subject','owner');
INSERT INTO catalog_items(id,workspace_id,name,sku,unit) VALUES(:'item',:'ws','Item','test','unit');
INSERT INTO module_entitlements(workspace_id,module_id,version,granted_by,source)
    VALUES(:'ws','rental.basic','0.1.0','qa','qa');
INSERT INTO module_installations(workspace_id,module_id,version,status)
    VALUES(:'ws','rental.basic','0.1.0','active');

INSERT INTO audit_events(workspace_id,actor_subject_id,action,created_at)
    VALUES (:'ws',:'subject','rental_contract_created',now()),(:'ws',:'subject','rental_handed_over',now()),
           (:'ws',:'subject','rental_contract_created',now()-interval '10 days'),(:'ws',:'subject','ignore_me',now());

SET LOCAL app.current_subject_id=:'subject';
SET LOCAL app.current_workspace_id=:'ws';
SET LOCAL qa.actor=:'actor';
SET LOCAL qa.item=:'item';
-- This session predates the optional management controls.
DELETE FROM umnia_management.controls WHERE target=:'subject' AND module='';
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 d text:=repeat('a',64);
 r uuid;
BEGIN
 ASSERT NOT has_any_column_privilege('umnia_business','umnia_management.module_keys','SELECT');
 ASSERT NOT has_any_column_privilege('umnia_management','umnia_management.module_keys','SELECT');
 ASSERT app.owner_module_key(w,'issue',NULL,d,365) IS NULL;
 ASSERT app.owner_module_key(gen_random_uuid(),'issue',NULL,d,30) IS NULL;
 r:=(app.owner_module_key(w,'issue',NULL,d,30)->>'revision')::uuid;
 ASSERT r IS NOT NULL;
 ASSERT app.owner_module_key(w,'issue',NULL,d,30) IS NULL;
 ASSERT app.owner_module_key(w,'rotate',gen_random_uuid(),d,30) IS NULL;
 ASSERT app.external_modules(w,repeat('b',64)) IS NULL;
 ASSERT app.external_modules(gen_random_uuid(),d) IS NULL;
 ASSERT app.external_modules(w,d)='{"modules":[{"module_id":"rental.basic","status":"active"}]}'::jsonb;
 -- Even across a minute boundary a burst of 121 cannot all succeed.
 FOR i IN 1..121 LOOP
    EXIT WHEN app.external_modules(w,d)='{"limited":true}'::jsonb;
    ASSERT i<121;
 END LOOP;
 ASSERT app.owner_module_key(w,'revoke',r,NULL,0)='{}'::jsonb;
 ASSERT app.external_modules(w,d) IS NULL;
 ASSERT app.owner_module_key(w,'issue',NULL,d,30)->>'active'='true';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $test$
DECLARE
    base jsonb := jsonb_build_object('actor',current_setting('qa.actor'));
    users jsonb := base || '{"action":"list_users","search":"subject@qa.invalid"}';
    apps jsonb := base || '{"action":"list_apps","search":"Management QA"}';
    row_data jsonb;
    cmd jsonb;
BEGIN
    ASSERT NOT has_any_column_privilege(current_user,'public.audit_events','SELECT');
    ASSERT NOT has_column_privilege('umnia_management_exec','public.audit_events','details','SELECT');
    row_data := umnia_management.dispatch(base || jsonb_build_object('action','analytics','days',7,'request_id',gen_random_uuid()));
    ASSERT row_data->'usage' @> '[{"category":"rental.basic","feature":"","events":2,"businesses":1},
        {"category":"rental.basic","feature":"rental_contract_created","events":1,"businesses":1}]'::jsonb;
    ASSERT row_data::text NOT LIKE '%ignore_me%';
    ASSERT jsonb_array_length(row_data->'daily')=7 AND row_data->>'businesses'='1';
    ASSERT row_data#>>'{daily,0,events}'='2' AND row_data#>>'{daily,1,events}'='0';
    ASSERT row_data#>>'{daily,0,day}'=(now() AT TIME ZONE 'Asia/Jakarta')::date::text;
    row_data := umnia_management.dispatch(base || jsonb_build_object('action','analytics','days',30,'request_id',gen_random_uuid()));
    ASSERT row_data->'usage' @> '[{"category":"rental.basic","feature":"","events":3,"businesses":1}]'::jsonb;
    ASSERT NOT has_table_privilege(current_user,'public.identity_subjects','SELECT');
    ASSERT NOT has_table_privilege(current_user,'umnia_management.audit','SELECT');
    ASSERT NOT has_table_privilege(current_user,'umnia_management.controls','UPDATE');
    ASSERT NOT has_function_privilege('umnia_business','umnia_management.dispatch(jsonb)','EXECUTE');
    row_data := umnia_management.dispatch(base || jsonb_build_object('action','list_users','request_id',gen_random_uuid(),'search','page.invalid'));
    ASSERT jsonb_array_length(row_data->'items')=10 AND (row_data->>'more')::boolean;
    row_data := umnia_management.dispatch(users || jsonb_build_object('request_id',gen_random_uuid()))#>'{items,0}';
    ASSERT row_data->>'sessions'='1' AND row_data-ARRAY['id','label','sessions','blocked','version','vip','vip_until','vip_revision','pending_orders']='{}'::jsonb;
    cmd := base || jsonb_build_object('request_id',gen_random_uuid(),'action','suspend_user','target',row_data->>'id',
        'version',row_data->>'version','reason','QA case');
    ASSERT umnia_management.dispatch(cmd)='{"ok":true}';
    ASSERT umnia_management.dispatch(cmd)='{"ok":true}';
    BEGIN
        PERFORM umnia_management.dispatch(cmd || '{"reason":"different"}');
        RAISE EXCEPTION 'duplicate request accepted';
    EXCEPTION WHEN invalid_parameter_value THEN NULL;
    END;
    ASSERT umnia_management.dispatch(cmd || jsonb_build_object('request_id',gen_random_uuid(),'action','resume_user'))='{"ok":false}';
    row_data := umnia_management.dispatch(users || jsonb_build_object('request_id',gen_random_uuid()))#>'{items,0}';
    ASSERT row_data->>'sessions'='0' AND row_data->>'blocked'='true';
    row_data := umnia_management.dispatch(apps || jsonb_build_object('request_id',gen_random_uuid()))#>'{items,0}';
    ASSERT row_data->>'active'='true' AND row_data->>'blocked'='false';
    cmd := base || jsonb_build_object('request_id',gen_random_uuid(),'action','pause_module','target',row_data->>'id',
        'module',row_data->>'module','version',row_data->>'version','reason','QA pause');
    ASSERT umnia_management.dispatch(cmd)='{"ok":true}';
    ASSERT umnia_management.dispatch(cmd || jsonb_build_object('request_id',gen_random_uuid(),'module','finance.basic'))='{"ok":false}';
END
$test$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $blocked$
DECLARE
    uid uuid := current_setting('app.current_subject_id');
    ws uuid := current_setting('app.current_workspace_id');
BEGIN
    ASSERT app.external_modules(ws,repeat('a',64)) IS NULL;
    ASSERT app.owner_module_key(ws,'issue',NULL,repeat('a',64),30) IS NULL;
    ASSERT NOT EXISTS (SELECT FROM module_entitlements WHERE workspace_id=ws);
    ASSERT NOT EXISTS (SELECT FROM module_installations WHERE workspace_id=ws);
    ASSERT NOT EXISTS (SELECT FROM sessions WHERE subject_id=uid);
    BEGIN
        INSERT INTO sessions(subject_id,token_hash,expires_at) VALUES(uid,'blocked',now()+interval '1 hour');
        RAISE EXCEPTION 'login accepted';
    EXCEPTION WHEN SQLSTATE 'U0001' THEN NULL;
    END;
    BEGIN
        INSERT INTO physical_assets(workspace_id,catalog_item_id,serial) VALUES(ws,current_setting('qa.item')::uuid,'blocked');
        RAISE EXCEPTION 'write accepted';
    EXCEPTION WHEN insufficient_privilege THEN ASSERT SQLERRM='application paused';
    END;
    UPDATE module_installations SET status='inactive' WHERE workspace_id=ws;
    ASSERT NOT FOUND;
END
$blocked$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $resume$
DECLARE
    base jsonb := jsonb_build_object('actor',current_setting('qa.actor'));
    row_data jsonb;
    op text;
BEGIN
    FOREACH op IN ARRAY ARRAY['resume_user','resume_module'] LOOP
        row_data := umnia_management.dispatch(base || jsonb_build_object('request_id',gen_random_uuid()) ||
            CASE WHEN op='resume_user' THEN '{"action":"list_users","search":"subject@qa.invalid"}'::jsonb
            ELSE '{"action":"list_apps","search":"Management QA"}'::jsonb END)#>'{items,0}';
        ASSERT row_data->>'blocked'='true';
        ASSERT umnia_management.dispatch(base || jsonb_build_object('request_id',gen_random_uuid(),'action',op,
            'target',row_data->>'id','module',row_data->>'module','version',row_data->>'version','reason','QA resume'))='{"ok":true}';
    END LOOP;
END
$resume$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ BEGIN
 ASSERT app.external_modules(current_setting('app.current_workspace_id')::uuid,repeat('a',64)) IS NULL;
END $$;
INSERT INTO sessions(subject_id,token_hash,expires_at) VALUES(:'subject','next',now()+interval '1 hour');
INSERT INTO physical_assets(workspace_id,catalog_item_id,serial) VALUES(:'ws',:'item','allowed');
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $revoke$
DECLARE
    base jsonb := jsonb_build_object('actor',current_setting('qa.actor'));
    row_data jsonb;
BEGIN
    row_data := umnia_management.dispatch(base || jsonb_build_object('request_id',gen_random_uuid(),
        'action','list_users','search','subject@qa.invalid'))#>'{items,0}';
    ASSERT umnia_management.dispatch(base || jsonb_build_object('request_id',gen_random_uuid(),'action','revoke_sessions',
        'target',row_data->>'id','version',row_data->>'version','reason','QA revoke'))='{"ok":true}';
END
$revoke$;
RESET SESSION AUTHORIZATION;
DO $verify$
BEGIN
    ASSERT NOT EXISTS (SELECT FROM sessions WHERE subject_id=current_setting('app.current_subject_id')::uuid);
    ASSERT (SELECT count(*) FROM umnia_management.audit WHERE actor=current_setting('qa.actor')::uuid
        AND outcome AND action='suspend_user' AND reason='QA case')=1;
    ASSERT (SELECT count(*) FROM module_entitlements WHERE workspace_id=current_setting('app.current_workspace_id')::uuid)=1;
    ASSERT EXISTS (SELECT FROM module_installations WHERE workspace_id=current_setting('app.current_workspace_id')::uuid AND status='active');
END
$verify$;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
CREATE FUNCTION pg_temp.shop(op text, data jsonb, subject uuid) RETURNS jsonb LANGUAGE sql AS $$
    SELECT umnia_management.dispatch(jsonb_build_object('actor',current_setting('qa.actor'),'request_id',gen_random_uuid(),
      'reason','QA commerce','action',op,'target',subject,'payload',data))
$$;
SAVEPOINT trial;
DO $$ DECLARE u uuid:=current_setting('qa.actor')::uuid;
 plan jsonb:='{"kind":"plan","module":"inventory.basic","price":"10000","duration":"1","unit":"month","code":"TRY","label":"Stok"}';
BEGIN
 ASSERT pg_temp.shop('create_offer',plan||'{"trial_days":"-1"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('create_offer',plan||'{"trial_days":"7"}',u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 req jsonb:=jsonb_build_object('id',c#>>'{plans,0,id}');
BEGIN
 ASSERT c#>>'{plans,0,trial_days}'='7',c;
 ASSERT app.owner_subscription(w,'trial',req||'{"trial_days":"30"}')='{"ok":false}';
 ASSERT app.owner_subscription(gen_random_uuid(),'trial',req)='{"ok":false}';
 ASSERT app.owner_subscription(w,'trial',req)->>'status'='started';
 ASSERT app.owner_subscription(w,'trial',req)='{"ok":false}';
 ASSERT EXISTS(SELECT FROM module_entitlements WHERE workspace_id=w AND module_id='inventory.basic');
 c:=app.owner_subscription(w,'catalog','{}');
 ASSERT c#>>'{plans,0,trial_days}'='0' AND c->'receipts'='[]' AND c->'pending'='[]',c;
 ASSERT (c#>>'{trials,0,valid_until}')::timestamptz=now()+interval '7 days';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM umnia_management.receipts);
 ASSERT NOT has_table_privilege('umnia_business','umnia_management.trials','INSERT');
END $$;
INSERT INTO module_installations(workspace_id,module_id,version,status)
 VALUES(:'ws','inventory.basic','0.1.0','active');
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE w uuid:=current_setting('app.current_workspace_id')::uuid;
BEGIN
 ASSERT app.owner_module_key(w,'issue',NULL,repeat('a',64),7)->>'active'='true';
 ASSERT jsonb_array_length(app.external_modules(w,repeat('a',64))->'modules')=2;
END $$;
RESET SESSION AUTHORIZATION;
UPDATE umnia_management.controls SET blocked=true WHERE target=:'ws' AND module='rental.basic';
UPDATE umnia_management.trials SET valid_from=now()-interval '8 days',valid_until=now()-interval '1 day';
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM module_entitlements WHERE module_id='inventory.basic');
 ASSERT app.external_modules(current_setting('app.current_workspace_id')::uuid,repeat('a',64))='{"modules":[]}'::jsonb;
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK TO trial;
SAVEPOINT bundle;
DO $$ DECLARE
 u uuid:=current_setting('app.current_subject_id')::uuid;
 plan jsonb:='{"kind":"plan","code":"MIX","label":"Paket Toko","module":"bundle.basic","price":"60000","duration":"1","unit":"month"}';
BEGIN
 ASSERT pg_temp.shop('create_offer',plan||jsonb_build_object('items','{"finance.basic":30000,"finance.advanced":30000}'),u)='{"ok":false}';
 ASSERT pg_temp.shop('create_offer',plan||jsonb_build_object('items','{"finance.basic":20000,"inventory.basic":30000}'),u)='{"ok":false}';
 ASSERT pg_temp.shop('create_offer',plan||jsonb_build_object('items','{"rental.basic":10000,"finance.basic":20000,"inventory.basic":30000}'),u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"bank","code":"BANK","label":"Bank QA","destination":"Rekening QA"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","module":"inventory.basic","price":50000,"trial_days":5,"duration":1,"unit":"month","code":"SINGLE","label":"Stok"}',u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb:=jsonb_build_object('id',c#>>'{plans,0,id}','channel',c#>>'{channels,0,id}');
 q jsonb:=app.owner_subscription(w,'quote',p);
 order_data jsonb;
BEGIN
 ASSERT q @> '{"amount":50000,"lines":[{"module":"rental.basic","owned":true,"amount":0},{"module":"finance.basic","owned":false,"amount":20000},{"module":"inventory.basic","amount":30000}]}',q;
 p:=p||jsonb_build_object('amount','50000','reference','MIX-1','revision',q->>'revision');
 ASSERT app.owner_subscription(w,'checkout',p||'{"amount":"60000"}')='{"ok":false}';
 order_data:=app.owner_subscription(w,'checkout',p);
 ASSERT order_data->>'status'='pending' AND app.owner_subscription(w,'checkout',p)=order_data;
 ASSERT app.owner_subscription(w,'quote',p||jsonb_build_object('id',c#>>'{plans,1,id}'))='{"ok":false}';
 ASSERT app.owner_subscription(w,'trial',jsonb_build_object('id',c#>>'{plans,1,id}'))='{"ok":false}';
 PERFORM set_config('qa.bundle',p::text,true);
END $$;
RESET SESSION AUTHORIZATION;
SAVEPOINT stale_bundle;
INSERT INTO module_entitlements(workspace_id,module_id,version,granted_by,source)
 VALUES(:'ws','inventory.basic','0.1.0','qa','qa');
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":false}';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM umnia_management.receipts);
 ASSERT EXISTS(SELECT FROM umnia_management.subscription_orders WHERE status='pending');
END $$;
ROLLBACK TO stale_bundle;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ BEGIN
 ASSERT (SELECT count(*)=1 AND sum(amount)=50000 FROM umnia_management.receipts);
 ASSERT (SELECT count(*)=2 AND sum(amount)=50000 FROM umnia_management.open_periods);
 ASSERT (SELECT count(*)=3 FROM module_entitlements);
 ASSERT EXISTS(SELECT FROM module_entitlements WHERE module_id='rental.basic' AND source='qa');
END $$;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE w uuid:=current_setting('app.current_workspace_id')::uuid; p jsonb:=current_setting('qa.bundle');
BEGIN
 ASSERT app.owner_subscription(w,'checkout',p)->>'status'='approved';
 ASSERT app.owner_subscription(w,'quote',p)='{"ok":false}';
 ASSERT (SELECT count(*)=3 FROM module_entitlements);
END $$;
RESET SESSION AUTHORIZATION;
-- Switching Finance uses only the Finance share. Inventory stays accessible.
INSERT INTO module_installations(workspace_id,module_id,version,status)
 VALUES(:'ws','finance.basic','0.1.0','active');
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ BEGIN
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","code":"PLUS","label":"Lengkap","module":"finance.advanced","trial_days":7,"price":"100000","unit":"month","duration":"1"}',current_setting('app.current_subject_id')::uuid)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb; q jsonb;
BEGIN
 SELECT jsonb_build_object('id',v->>'id','channel',c#>>'{channels,0,id}') INTO p
   FROM jsonb_array_elements(c->'plans') v WHERE v->>'module'='finance.advanced' AND v->>'trial_days'='0';
 q:=app.owner_subscription(w,'quote',p);
 ASSERT q @> '{"amount":80000,"credit":20000,"previous":"finance.basic"}',q;
 p:=p||jsonb_build_object('revision',q->>'revision','amount','80000','reference','UPGRADE');
 ASSERT app.owner_subscription(w,'checkout',p)->>'status'='pending';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ BEGIN
 ASSERT (SELECT count(*)=2 FROM umnia_management.open_periods WHERE module IN ('finance.advanced','inventory.basic'));
 ASSERT NOT EXISTS(SELECT FROM umnia_management.open_periods WHERE module='finance.basic');
END $$;
ROLLBACK TO bundle;
DO $billing$
DECLARE
 u uuid:=current_setting('app.current_subject_id')::uuid;
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 today date:=(now() AT TIME ZONE 'Asia/Jakarta')::date;
 payment jsonb;
BEGIN
 ASSERT pg_temp.shop('register_module','{"module":"salon.basic","label":"Salon","release":"1.0.0","description":"Contoh salon"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('register_module','{"module":"salon.basic","label":"Salon","release":"2.0.0","description":"Contoh salon"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('store','{"kind":"catalog"}',u)->'records' @> '[{"module":"salon.basic","enabled":false}]';
 ASSERT pg_temp.shop('create_offer','{"kind":"level","code":"GOLD","label":"Emas"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","code":"SPECIAL","label":"Emas stok","module":"inventory.basic","price":"10000","unit":"month","duration":"1","tier":"GOLD"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"qris","code":"QR01","label":"QRIS QA","destination":"Merchant QA","key_ref":"UMNIA_PAY_QA","webhook":"https://qa.invalid/event","callback":"https://qa.invalid/return"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"qris","code":"QR02","label":"QRIS QA","destination":"Merchant QA","key_ref":"raw-secret"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('create_offer','{"kind":"bank","code":"BANK","label":"Bank QA","destination":"Rekening QA"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer',jsonb_build_object('kind','voucher','code','TEST','label','Potongan','percent',10,'quota',1,'starts',today,'ends',today),u)='{"ok":true}';
 payment:=jsonb_build_object('workspace',w,'reference','TX-1',
    'id',pg_temp.shop('store','{"kind":"plan"}',u)#>>'{records,0,id}',
    'channel',pg_temp.shop('store','{"kind":"bank"}',u)#>>'{records,0,id}',
    'promo',pg_temp.shop('store','{"kind":"voucher"}',u)#>>'{records,0,id}');
 ASSERT pg_temp.shop('quote',payment,u)='{"ok":false}';
 ASSERT pg_temp.shop('set_vip',jsonb_build_object('tier','GOLD','ends',today,'revision','initial'),u)='{"ok":true}';
 ASSERT umnia_management.dispatch(jsonb_build_object('action','pause_module','request_id',gen_random_uuid(),'actor',current_setting('qa.actor'),
    'target',w,'module','inventory.basic','reason','QA test','version',repeat('a',32)))='{"ok":false}';
 ASSERT pg_temp.shop('quote',payment,u)#>>'{records,0,amount}'='9000';
 payment:=payment||jsonb_build_object('revision',pg_temp.shop('quote',payment,u)#>>'{records,0,revision}');
 ASSERT pg_temp.shop('pay',payment||'{"amount":"9999"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('pay',payment||'{"amount":"9000"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('pay',payment||'{"amount":"9000","reference":"TX-2"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('quote',payment,u)='{"ok":false}';
 payment:=payment-'promo';
 payment:=payment||jsonb_build_object('revision',pg_temp.shop('quote',payment,u)#>>'{records,0,revision}');
 ASSERT pg_temp.shop('pay',(payment-'promo')||'{"amount":"10000"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('store','{"kind":"receipts"}',u)#>>'{records,0,reference}'='TX-1';
 ASSERT pg_temp.shop('pay',payment||'{"amount":"10000","reference":"TX-2"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('store',jsonb_build_object('kind','income','days','1','as_of',now()),NULL)#>'{records}' @> '[{"reference":"TX-1","amount":9000},{"reference":"TX-2","amount":10000}]';
 ASSERT umnia_management.dispatch(jsonb_build_object('actor',current_setting('qa.actor'),'action','analytics','days',1,'request_id',gen_random_uuid()))#>'{daily,0}' @> '{"income":"19000","receipts":2,"events":2}';
 ASSERT pg_temp.shop('store',jsonb_build_object('kind','income','days','1','as_of',now()-interval '1 second'),NULL)->'records'='[]'::jsonb;
 ASSERT pg_temp.shop('pay',payment||'{"amount":"10000","reference":"TX-3"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('set_vip','{"tier":"","revision":"initial"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('set_vip',jsonb_build_object('tier','','revision',umnia_management.dispatch(jsonb_build_object('action','list_users','request_id',gen_random_uuid(),'actor',current_setting('qa.actor'),'search','subject@qa.invalid'))#>>'{items,0,vip_revision}'),u)='{"ok":true}';

 ASSERT pg_temp.shop('quote',payment-'promo',u)='{"ok":false}';
END
$billing$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
SELECT 1 / count(*) FROM module_entitlements WHERE module_id='inventory.basic';
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ BEGIN
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","code":"PUBLIC","label":"Stok","module":"inventory.basic","price":"12000","unit":"month","duration":"1"}',current_setting('qa.actor')::uuid)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $buyer$
DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb:=jsonb_build_object('id',c#>>'{plans,0,id}','channel',c#>>'{channels,0,id}');
 q jsonb;
 result jsonb;
BEGIN
 ASSERT NOT has_table_privilege(current_user,'umnia_management.subscription_orders','SELECT');
 ASSERT app.owner_subscription(gen_random_uuid(),'catalog','{}')='{"ok":false}';
 ASSERT jsonb_array_length(c->'plans')=1 AND jsonb_array_length(c->'receipts')=2;
 ASSERT c::text NOT LIKE '%UMNIA_PAY%' AND c::text NOT LIKE '%webhook%' AND c::text NOT LIKE '%TEST%';
 ASSERT app.owner_subscription(w,'quote',p||'{"voucher":"TEST"}')='{"ok":false}';
 q:=app.owner_subscription(w,'quote',p);
 ASSERT q->>'amount'='12000' AND q->>'destination'='Rekening QA';
 p:=p||jsonb_build_object('revision',q->>'revision','reference','TX-3','amount','12000');
 ASSERT app.owner_subscription(w,'checkout',p||'{"amount":"1"}')='{"ok":false}';
 result:=app.owner_subscription(w,'checkout',p);
 ASSERT result->>'status'='pending' AND app.owner_subscription(w,'checkout',p)=result;
 ASSERT app.owner_subscription(w,'quote',p-'reference'-'revision'-'amount')='{"ok":false}';
 ASSERT app.owner_subscription(w,'checkout',p||'{"reference":"TX-4"}')='{"ok":false}';
 ASSERT jsonb_array_length(app.owner_subscription(w,'catalog','{}')->'receipts')=2;
 PERFORM set_config('qa.order',p::text,true);
END
$buyer$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $review$
DECLARE
 u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders","page":"1"}',u)#>'{records,0}';
 p jsonb:=jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve');
BEGIN
 ASSERT r->>'reference'='TX-3' AND r->>'amount'='12000';
 ASSERT pg_temp.shop('review_order',p,gen_random_uuid())='{"ok":false}';
 ASSERT pg_temp.shop('review_order',p||'{"revision":"wrong"}',u)='{"ok":false}';
 ASSERT pg_temp.shop('review_order',p,u)='{"ok":true}';
 ASSERT pg_temp.shop('review_order',p,u)='{"ok":false}';
END
$review$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 p jsonb:=current_setting('qa.order')::jsonb;
BEGIN
 ASSERT app.owner_subscription(w,'checkout',p)->>'status'='approved';
 ASSERT jsonb_array_length(app.owner_subscription(w,'catalog','{}')->'receipts')=3;
 p:=p||jsonb_build_object('revision',app.owner_subscription(w,'quote',p)->>'revision','reference','TX-4');
 ASSERT app.owner_subscription(w,'checkout',p)->>'status'='pending';
END $$;
RESET SESSION AUTHORIZATION;
UPDATE umnia_management.offers SET enabled=false WHERE kind='plan' AND code='PUBLIC';
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE
 u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":false}';
 ASSERT umnia_management.dispatch(jsonb_build_object('actor',current_setting('qa.actor'),'request_id',gen_random_uuid(),
     'action','list_users','search','subject@qa.invalid'))#>>'{items,0,pending_orders}'='1';
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','reject'),u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ BEGIN ASSERT (SELECT count(*) FROM umnia_management.receipts)=3; END $$;
-- First expiry falls within the week, but renewal protects the subscription.
UPDATE umnia_management.receipts SET valid_until=now()+interval '1 day' WHERE reference='TX-1';
INSERT INTO umnia_management.receipts(id,subject,workspace,module,reference,amount,valid_from,valid_until,plan,channel)
 VALUES(gen_random_uuid(),:'subject',:'ws','finance.basic','QA-FREE',0,now(),now()+interval '7 days','{}','{}'),
       (gen_random_uuid(),:'subject',:'ws','rental.basic','QA-OLD',100,now()-interval '40 days',now()-interval '1 day','{}','{}');
UPDATE umnia_management.receipts SET paid_at=now()-interval '40 days' WHERE reference='QA-OLD';
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE
 p jsonb:=jsonb_build_object('kind','subscriptions','days','30','as_of',now(),'page','1');
 report jsonb:=pg_temp.shop('store',p,NULL);
BEGIN
 ASSERT report->'subscriptions'='{"active":1,"expiring":1,"sales":[{"module":"inventory.basic","purchases":3,"income":"31000"}]}'::jsonb;
 ASSERT jsonb_array_length(report->'records')=2 AND report#>>'{records,0,module}'='finance.basic';
 ASSERT report#>>'{records,1,module}'='inventory.basic' AND (report#>>'{records,1,valid_until}')::timestamptz > now()+interval '7 days';
 ASSERT report#>>'{records,0,customer}'='subject@qa.invalid' AND NOT (report#>'{records,0}' ? 'subject');
 ASSERT pg_temp.shop('store',p||'{"page":"2"}',NULL)->'records'='[]'::jsonb;
 ASSERT pg_temp.shop('store',p||jsonb_build_object('as_of',now()-interval '1 second'),NULL)#>>'{subscriptions,active}'='0';
END $$;
RESET SESSION AUTHORIZATION;
UPDATE umnia_management.receipts SET valid_until=now()-interval '1 day';
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM module_entitlements WHERE module_id='inventory.basic');
 ASSERT EXISTS(SELECT FROM module_entitlements WHERE module_id='rental.basic');
END $$;
RESET SESSION AUTHORIZATION;
-- A paid renewal must not unlock an expired module during a gap.
SAVEPOINT future_period;
INSERT INTO umnia_management.receipts(id,subject,workspace,module,reference,amount,valid_from,valid_until,plan,channel)
 VALUES (gen_random_uuid(),:'subject',:'ws','inventory.basic','NEXT-PERIOD',12000,
         now()+interval '1 day',now()+interval '2 days','{}','{}');
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM module_entitlements WHERE module_id='inventory.basic'), 'future renewal granted early';
 ASSERT EXISTS(SELECT FROM module_entitlements WHERE module_id='rental.basic');
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK TO future_period;
INSERT INTO audit_events(id,workspace_id,actor_subject_id,action,details)
 VALUES (gen_random_uuid(),:'ws',:'subject','ai_chat_requested','{"model":12345}'),
        (:'item',:'ws',:'subject','ai_chat_requested','{"model":"model:free","service":"managed","prompt":"private"}'),
        (gen_random_uuid(),:'ws',:'subject','ai_sandbox_requested','{"model":"model:free","service":"managed"}'),
        (gen_random_uuid(),:'ws',:'subject','ai_chat_requested','{"model":"model:free","service":"deepseek"}'),
        (gen_random_uuid(),:'ws',:'subject','ai_chat_requested','{"model":"sk-private"}');
INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_id,details)
 VALUES (:'ws',:'subject','ai_tokens_reported',:'item','{"input":1234,"output":56}');
INSERT INTO audit_events(workspace_id,actor_subject_id,action,entity_id,details)
 SELECT workspace_id,actor_subject_id,'ai_tokens_reported',id,'{"input":"1","output":2}'
 FROM audit_events WHERE action='ai_sandbox_requested';
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE
 report jsonb:=umnia_management.dispatch(jsonb_build_object('actor',current_setting('qa.actor'),'action','analytics','days',90,'request_id',gen_random_uuid()));
BEGIN
 ASSERT NOT has_table_privilege(current_user,'umnia_management.ai_meter','SELECT');
 ASSERT jsonb_array_length(report->'models')=3 AND octet_length(report::text)<32768;
 ASSERT report#>'{models,0}' @> '{"service":"managed","model":"model:free","requests":2,"businesses":1,"reported":1,"tokens":"1290"}';
 ASSERT report#>>'{daily,0,ai_requests}'='5' AND report#>>'{daily,1,ai_requests}'='0';
 ASSERT report->'models' @> '[{"model":"unknown","requests":2}]'::jsonb;
 ASSERT report::text NOT LIKE '%private%' AND report::text NOT LIKE '%prompt%';
END $$;
RESET SESSION AUTHORIZATION;
-- A half-used period plus a prepaid renewal. No changes until approval.
INSERT INTO module_entitlements(workspace_id,module_id,version,granted_by,source)
 VALUES(:'ws','finance.basic','0.1.0','qa','subscription');
INSERT INTO module_installations(workspace_id,module_id,version,status)
 VALUES(:'ws','finance.basic','0.1.0','active');
INSERT INTO umnia_management.receipts(id,subject,workspace,module,reference,amount,valid_from,valid_until,plan,channel)
 VALUES(gen_random_uuid(),:'subject',:'ws','finance.basic','OLD-PERIOD',60000,now()-interval '15 days',now()+interval '15 days','{}','{}'),
       (gen_random_uuid(),:'subject',:'ws','finance.basic','RENEWAL',10000,now()+interval '15 days',now()+interval '20 days','{}','{}');
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
BEGIN
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","code":"ADV","label":"Lengkap","module":"finance.advanced","price":"100000","unit":"month","duration":"1"}',u)='{"ok":true}';
 ASSERT pg_temp.shop('create_offer','{"kind":"plan","code":"BASIC","label":"Sederhana","module":"finance.basic","price":"20000","unit":"month","duration":"1"}',u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb; q jsonb; result jsonb;
BEGIN
 SELECT jsonb_build_object('id',v->>'id','channel',c#>>'{channels,0,id}') INTO p
   FROM jsonb_array_elements(c->'plans') v WHERE v->>'module'='finance.advanced';
 q:=app.owner_subscription(w,'quote',p);
 ASSERT q @> '{"amount":60000,"credit":40000,"previous":"finance.basic"}',q;
 p:=p||jsonb_build_object('revision',q->>'revision','amount','60000','reference','SWITCH-1');
 ASSERT app.owner_subscription(w,'checkout',p||'{"amount":"1"}')='{"ok":false}';
 result:=app.owner_subscription(w,'checkout',p);
 ASSERT result->>'status'='pending' AND app.owner_subscription(w,'checkout',p)=result;
 ASSERT EXISTS (SELECT FROM module_installations WHERE workspace_id=w AND module_id='finance.basic' AND status='active');
 ASSERT app.owner_subscription(w,'cancel',jsonb_build_object('id',result->>'id')) @> '{"status":"cancelled"}';
 ASSERT app.owner_subscription(w,'checkout',p||'{"reference":"SWITCH-2"}') @> '{"status":"pending"}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
 p jsonb:=jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve');
BEGIN
 ASSERT r->>'reference'='SWITCH-2' AND r->>'amount'='60000',r;
 ASSERT pg_temp.shop('review_order',p,u)='{"ok":true}';
 ASSERT pg_temp.shop('review_order',p,u)='{"ok":false}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE w uuid:=current_setting('app.current_workspace_id')::uuid;
BEGIN
 ASSERT app.can_adjust_deposit(w);
 ASSERT EXISTS (SELECT FROM module_installations WHERE workspace_id=w AND module_id='finance.advanced' AND status='active');
 ASSERT NOT EXISTS (SELECT FROM module_installations WHERE workspace_id=w AND module_id='finance.basic' AND status='active');
END $$;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb; q jsonb;
BEGIN
 ASSERT c->>'finance_credit'='0';
 SELECT jsonb_build_object('id',v->>'id','channel',c#>>'{channels,0,id}') INTO p
   FROM jsonb_array_elements(c->'plans') v WHERE v->>'module'='finance.basic';
 q:=app.owner_subscription(w,'quote',p);
 -- The original payment plus applied credit funded this period. Reuse neither old receipt.
 ASSERT q @> '{"previous":"finance.advanced","amount":0,"credit":100000,"applied":20000,"remaining":80000}',q;
 p:=p||jsonb_build_object('revision',q->>'revision','amount','0','reference','SWITCH-3');
 ASSERT app.owner_subscription(w,'checkout',p) @> '{"status":"pending"}';
END $$;
RESET SESSION AUTHORIZATION;
-- Simulate an expired order. The old period can no longer be credited.
SAVEPOINT expired;
UPDATE umnia_management.receipts SET valid_from=now()-interval '1 month',valid_until=now()-interval '1 second'
 WHERE reference='SWITCH-2';
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":false}';
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK TO expired;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ DECLARE
 w uuid:=current_setting('app.current_workspace_id')::uuid;
 c jsonb:=app.owner_subscription(w,'catalog','{}');
 p jsonb; q jsonb;
BEGIN
 ASSERT c->>'finance_credit'='80000',c->>'finance_credit';
 ASSERT app.can_adjust_deposit(w);
 ASSERT EXISTS (SELECT FROM module_installations WHERE workspace_id=w AND module_id='finance.basic' AND status='active');
 ASSERT NOT EXISTS (SELECT FROM module_installations WHERE workspace_id=w AND module_id='finance.advanced' AND status='active');
 SELECT jsonb_build_object('id',v->>'id','channel',c#>>'{channels,0,id}') INTO p
   FROM jsonb_array_elements(c->'plans') v WHERE v->>'module'='finance.basic';
 q:=app.owner_subscription(w,'quote',p);
 ASSERT q @> '{"amount":0,"credit":0,"carried":80000,"applied":20000,"remaining":60000}',q;
 p:=p||jsonb_build_object('revision',q->>'revision','amount','0','reference','SWITCH-4');
 ASSERT app.owner_subscription(w,'checkout',p) @> '{"status":"pending"}';
END $$;
RESET SESSION AUTHORIZATION;
SET LOCAL SESSION AUTHORIZATION umnia_broker_qa;
DO $$ DECLARE u uuid:=current_setting('app.current_subject_id')::uuid;
 r jsonb:=pg_temp.shop('store','{"kind":"orders"}',u)#>'{records,0}';
BEGIN
 ASSERT pg_temp.shop('review_order',jsonb_build_object('id',r->>'id','revision',r->>'revision','decision','approve'),u)='{"ok":true}';
END $$;
RESET SESSION AUTHORIZATION;
DO $$ DECLARE w uuid:=current_setting('app.current_workspace_id')::uuid;
BEGIN
 ASSERT umnia_management.finance_credit(w)=60000;
 ASSERT umnia_management.finance_credit(gen_random_uuid())=0;
 ASSERT (SELECT sum(amount) FROM umnia_management.receipts WHERE reference LIKE 'SWITCH-%')=60000;
 ASSERT (SELECT count(*) FROM module_installations WHERE workspace_id=w AND module_id LIKE 'finance.%' AND status='active')=1;
 ASSERT (SELECT array_agg(r.reference::text ORDER BY r.reference) FROM umnia_management.edition_credits x
         JOIN umnia_management.receipts r ON r.id=x.original WHERE r.workspace=w)=ARRAY['OLD-PERIOD','RENEWAL','SWITCH-2'];
 ASSERT (SELECT count(*) FROM umnia_management.open_periods WHERE workspace=w AND module='finance.basic' AND valid_until>now())=2;
END $$;
ROLLBACK;
