---
id: TKT-FZ0AVCL
type: ticket
title: API conformance suite that runs without a UI
kind: test
priority: medium
effort: m
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

Phase 6 of DEC-QN21QLD (amendment of 2026-12-07). Today `e2e/` tests much of the
API through the SPA. When that suite leaves with rela-deck, rela needs an API
conformance suite that runs without a UI, so engine regressions are found in
rela and not separately by each UI repo.

Cover at least: ACL row gating and field redaction, writes through the entity
manager, the live event stream, `Host.API` and `Host.Watch`.

Done before the extraction: every behaviour the e2e suite checks at the API
level has a test in rela.
