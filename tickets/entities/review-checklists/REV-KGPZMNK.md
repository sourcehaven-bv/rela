---
id: REV-KGPZMNK
type: review-checklist
title: 'Review: syncContext drops every verified assertion claim (org, roles) via a plain composite literal'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] 198d8161d removed the syncContext restamp. Current sync uses the regular API. Pull, push and HTTP verified-claims regression tests passed.

## Manual Review

- [x] Verified the existing change on develop.
