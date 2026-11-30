alter table workflow.inbound_messages
    add column run_id uuid,
    add constraint fk_inbound_messages_on_run_id foreign key (run_id) references workflow.runs on delete set null;

create index idx_inbound_messages_run_id on workflow.inbound_messages (run_id) where run_id is not null;
