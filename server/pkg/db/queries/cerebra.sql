-- name: UpsertCerebraModelUnavailability :exec
-- Intelligent model routing (cerebra): durable half of the unavailability
-- cache. One row per (runtime, model); re-marking refreshes the window.
-- No foreign key on runtime_id per house rules — stale rows for deleted
-- runtimes never match and are harmless.
INSERT INTO cerebra_model_unavailability (
    runtime_id,
    model,
    marked_at,
    ttl_seconds
) VALUES (@runtime_id::uuid, @model::text, now(), @ttl_seconds::int)
ON CONFLICT (runtime_id, model)
DO UPDATE SET
    marked_at = now(),
    ttl_seconds = EXCLUDED.ttl_seconds;

-- name: ListActiveCerebraModelUnavailability :many
-- Only rows whose TTL window is still open; expired marks are left for a
-- future cleanup rather than deleted on read.
SELECT runtime_id, model, marked_at, ttl_seconds
FROM cerebra_model_unavailability
WHERE marked_at + make_interval(secs => ttl_seconds::double precision) > now();

-- name: DeleteCerebraModelUnavailabilityByRuntime :exec
-- Dependent cleanup when a runtime row is deleted (no FK by house rule):
-- stale marks never match a live runtime but are swept eagerly anyway.
DELETE FROM cerebra_model_unavailability
WHERE runtime_id = $1;
