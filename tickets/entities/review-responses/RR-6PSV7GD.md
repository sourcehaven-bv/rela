---
id: RR-6PSV7GD
type: review-response
title: Destination() drops Detail
finding: PageTab.Destination does not carry Detail, so callers see a tab with no target.
severity: significant
resolution: 'Documented on Destination: a detail tab has no navigation destination, and only entity pages, which are never navigation entries, hold one.'
status: addressed
---
