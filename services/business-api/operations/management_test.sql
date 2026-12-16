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
    ASSERT NOT has_table_privilege(current_user,'public.identity_subjects','SELECT');
    ASSERT NOT has_table_privilege(current_user,'umnia_management.audit','SELECT');
    ASSERT NOT has_table_privilege(current_user,'umnia_management.controls','UPDATE');
    ASSERT NOT has_function_privilege('umnia_business','umnia_management.dispatch(jsonb)','EXECUTE');
    row_data := umnia_management.dispatch(base || jsonb_build_object('action','list_users','request_id',gen_random_uuid(),'search','page.invalid'));
    ASSERT jsonb_array_length(row_data->'items')=10 AND (row_data->>'more')::boolean;
    row_data := umnia_management.dispatch(users || jsonb_build_object('request_id',gen_random_uuid()))#>'{items,0}';
    ASSERT row_data->>'sessions'='1' AND row_data-ARRAY['id','label','sessions','blocked','version']='{}'::jsonb;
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
ROLLBACK;
