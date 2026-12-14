---
id: RR-NRRCKXL
type: review-response
title: A proposing run could place a value in the cache of a live run
finding: rela.cache is keyed by script path, so one script used by a live and a proposing task shared its values.
severity: minor
resolution: 'A proposing run has its own cache namespace. Test: TestWriteMode_CacheIsSeparate.'
status: addressed
---
