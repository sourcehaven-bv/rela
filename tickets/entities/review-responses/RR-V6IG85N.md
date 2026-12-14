---
id: RR-V6IG85N
type: review-response
title: A compensating delete leaves an orphan for a role without delete
finding: CalDAV and llm creates write the entity, then the edge, then delete the entity as the caller.
severity: significant
resolution: Both use CreateLinked, which checks the edge before it writes anything.
status: addressed
---
