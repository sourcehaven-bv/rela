---
id: RR-LTVKLEM
type: review-response
title: Old writers still reuse legacy keys
finding: While a binary from before version 55 runs, its writer reuses keys without a suffix, so a late delete can still remove an object it reused.
severity: significant
resolution: Documented in migration 0055 and the postgres guide as the rule to keep the overlap of old and new binaries short. The race is the one that existed before this change and ends when the old binaries are gone.
status: addressed
---
