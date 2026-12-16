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
    ASSERT row_data->>'sessions'='1' AND row_data-ARRAY['id','label','sessions','blocked','version','vip','vip_until','vip_revision']='{}'::jsonb;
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
UPDATE umnia_management.receipts SET valid_until=now()-interval '1 day';
SET LOCAL SESSION AUTHORIZATION umnia_business;
DO $$ BEGIN
 ASSERT NOT EXISTS(SELECT FROM module_entitlements WHERE module_id='inventory.basic');
 ASSERT EXISTS(SELECT FROM module_entitlements WHERE module_id='rental.basic');
END $$;
RESET SESSION AUTHORIZATION;
ROLLBACK;
