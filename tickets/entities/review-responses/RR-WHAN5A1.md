---
id: RR-WHAN5A1
type: review-response
title: CalDAV and llm creates skipped relation triggers
finding: CreateLinked raises no relation_created event, so a trigger check that refuses the edge no longer ran on these two paths.
severity: significant
resolution: Both paths write the edge with CreateRelation again. CheckLinkedRelation asks the edge's checks before the entity is written.
status: addressed
---
