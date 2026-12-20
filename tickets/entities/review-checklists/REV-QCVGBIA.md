---
id: REV-QCVGBIA
type: review-checklist
title: 'Retrospective review of BUG-CPYTAIL — copy `relations: replace` deletes the DEFAULT face''s edge and leaves the target''s intact'
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] TestCopyReplace_DeletesTheTargetTail passed.

## Manual Review

- [x] The entity manager regression distinguishes the target face from the default face when replacing edges.
