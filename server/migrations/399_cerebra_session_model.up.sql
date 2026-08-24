-- Intelligent model routing (cerebra), step 2.
--
-- session_model records the model a session (issue thread or chat
-- conversation) last ran on, so the router can keep a session on the
-- same model ("session affinity") unless the task's complexity tier
-- escalates. NULL means no affinity has been established yet.
--
-- Real table names verified against migrations: `issue` (001) and
-- `chat_session` (033) — both singular.
ALTER TABLE issue ADD COLUMN IF NOT EXISTS session_model TEXT;
ALTER TABLE chat_session ADD COLUMN IF NOT EXISTS session_model TEXT;
