-- pgstore schema, version 60: the attempt a scheduled run belongs to
-- (TKT-VZWBK1G).
--
-- A task that proposes its changes must not propose them twice when its run is
-- repeated because the outcome was lost. The run and its retries share an
-- attempt: the id of the first run created after the last success.
--
-- A node of an older release ends runs without clearing the attempt.
-- attempt_after is the last_run at which the attempt was made, so once a
-- success moves last_run the attempt no longer counts.

ALTER TABLE scheduler_tasks ADD COLUMN IF NOT EXISTS attempt text NOT NULL DEFAULT '';
ALTER TABLE scheduler_tasks ADD COLUMN IF NOT EXISTS attempt_after timestamptz;
-- Empty for a run that an older node created. StartRun fills it.
ALTER TABLE scheduler_runs ADD COLUMN IF NOT EXISTS attempt text NOT NULL DEFAULT '';
