---
id: RR-4M39KXL
type: review-response
title: An id that also names a face skipped the checks on earlier ops
finding: The id P-1@draft was patched after a delete of that face, and gave a wrong base value.
severity: minor
resolution: 'Plan refuses an id with a face in it, also for relation ends. Test: TestPlan_RefusesBadShape.'
status: addressed
---
