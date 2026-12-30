insert into owners.owners(id,email) values (%(owner)s, %(owner)s::text || '@example.invalid');
insert into owners.services(id,owner_id,name) values (%(service)s,%(owner)s,'Santa demo');
insert into sales.connections(service_id,owner_id,shop_id,test,secret,return_url)
values (%(service)s,%(owner)s,'demo',false,'','https://example.invalid');
insert into channels_gateway.channels(service_id,platform,external_bot_id,bot_username,secret)
select %(service)s, p, %(service)s::text, 'demo', 'demo' from (values ('telegram'),('max')) a(p);
create temporary table sample on commit drop as
select i, gen_random_uuid() as client, gen_random_uuid() as dialog, gen_random_uuid() as run,
       %(start)s::timestamptz + ((i*i + i/7) %% 12) * interval '1 day'
       + (8 + i %% 12) * interval '1 hour' as t,
       case when i %% 3 = 0 then 'max' else 'telegram' end as platform
from generate_series(1,1000) a(i);
insert into dialogs.clients(id,display_name,created) select client,'demo',t from sample;
insert into dialogs.service_clients(service_id,client_id,created) select %(service)s,client,t from sample;
insert into dialogs.dialogs(id,service_id,type,created) select dialog,%(service)s,'private',t from sample;
insert into dialogs.dialog_clients(dialog_id,client_id) select dialog,client from sample;
insert into channels_gateway.channel_bindings(channel_id,external_chat_id,external_user_id,client_id,dialog_id)
select c.id, i::text,i::text,client,dialog from sample s join channels_gateway.channels c
on c.platform=s.platform and c.service_id=%(service)s;
insert into dialogs.messages(dialog_id,client_id,direction,text,processing_status,created)
select dialog,client,'inbound','demo','processed',t + n * interval '1 minute'
from sample cross join generate_series(1,8) as a(n)
union all select dialog,client,'inbound','demo','processed',t + interval '1 day' from sample where i <= 200;
insert into dialogs.messages(dialog_id,direction,text,delivery_status,created,updated)
select dialog,'outbound','demo',case when i <= 10 then 'failed' when i <= 15 then 'pending' else 'sent' end,
       t + interval '10 minutes', t + interval '11 minutes' from sample;
insert into workflow.runs(id,workflow_id,service_id,entry_block_id,status,snapshot,variables,state,dialog_id,client_id,created)
select run,gen_random_uuid(),%(service)s,'start','completed','{}','{}','{}',dialog,client,t from sample;
insert into workflow.inbound_messages(id,run_id)
select m.id,s.run from sample s join dialogs.messages m on m.dialog_id=s.dialog where m.direction='inbound';
insert into sales.payments(connection_id,attempt_id,service_id,run_id,client_id,order_id,request,provider_request,status,created,captured_at)
select c.id,gen_random_uuid(),c.service_id,run,client,i::text || '-' || n,
       '{"amount":{"value":"500.00","currency":"RUB"}}','{}',
       case when i <= 100 then 'succeeded' else 'canceled' end,t + n * interval '15 minutes',
       case when i <= 100 then t + n * interval '15 minutes' end
from sample cross join generate_series(1,2) as a(n) cross join sales.connections c
where c.service_id=%(service)s and (i <= 20 or (n=1 and i<=150));
insert into sales.refunds(payment_id,request_key,status,created)
select id,gen_random_uuid(),'succeeded',created + interval '1 day' from sales.payments
where service_id=%(service)s and order_id in ('1-1','2-1','3-1','4-1','5-1','6-1');
