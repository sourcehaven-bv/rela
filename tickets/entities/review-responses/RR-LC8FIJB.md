---
id: RR-LC8FIJB
type: review-response
title: Cascade delete reads conditions per source and records each refusal
finding: 'The dedup key includes the source id: one store read and one denied-write record per source.'
severity: significant
resolution: cascadeSources reads all sources in one batch and one refusal is recorded per kind of edge. TestRowGrants_CascadeCost.
status: addressed
---
