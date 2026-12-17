---
id: RR-0LLZ6YI
type: review-response
title: as_of reads before the horizon answer wrongly
finding: An as_of instant older than the oldest kept row reports the entity as not existing.
severity: significant
resolution: as_of before the stored horizon is refused with an error.
status: addressed
---
