---
id: RR-M3BZ2KA
type: review-response
title: The planning store exposed the soft delete writes
finding: Marking, restoring and purging still reached the real store.
severity: minor
resolution: 'They are refused; only the list of marked entities can be read. Test: TestPlanStore_RefusesWrites.'
status: addressed
---
