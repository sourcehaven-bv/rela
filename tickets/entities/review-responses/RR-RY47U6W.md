---
id: RR-RY47U6W
type: review-response
title: Superseded scan and hash clearing are expensive on postgres
finding: An index on created_at does not answer when the next row was created; deleting version rows clears content_hash on live rows so the sweep re-hashes everything.
severity: significant
resolution: superseded_at column stamped by the insert trigger with a partial index and batched backfill; the trigger skips the hash clear for non-latest rows.
status: addressed
---
