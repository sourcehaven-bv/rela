---
id: RR-FYJDTWC
type: review-response
title: hookCreate re-diffed the hook patch
finding: hookCreate rebuilt the patch with fmt.Sprint comparisons although runSaveHook had ch.Patch.
severity: minor
resolution: hookApplied carries the patch; hookCreate stores it directly.
status: addressed
---
