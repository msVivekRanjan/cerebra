-- Intelligent model routing (cerebra), step 3.
--
-- cerebra_model_unavailability is the durable half of the unavailability
-- cache: when a runtime's model hits a quota / rate-limit signal (parsed
-- from runtime logs), the router marks it here so routing avoids that
-- (runtime, model) pair until marked_at + ttl_seconds.
--
-- House rules: no foreign keys — runtime_id is a plain UUID column and
-- stale rows for deleted runtimes are harmless (they simply never match)
-- and are cleaned up in application code. No index needed at this size;
-- if one becomes necessary it must be added as its own
-- CREATE INDEX CONCURRENTLY migration.
CREATE TABLE IF NOT EXISTS cerebra_model_unavailability (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    runtime_id UUID NOT NULL,
    model TEXT NOT NULL,
    marked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ttl_seconds INT NOT NULL DEFAULT 3600,
    UNIQUE (runtime_id, model)
);
