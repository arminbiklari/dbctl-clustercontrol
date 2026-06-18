DROP TABLE IF EXISTS advisor_node_meta;
ALTER TABLE scheduled_task_definitions DROP COLUMN IF EXISTS trigger_requested_at;
