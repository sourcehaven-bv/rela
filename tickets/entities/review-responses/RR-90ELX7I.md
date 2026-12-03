---
id: RR-90ELX7I
type: review-response
title: Token may include a concurrent edge
finding: relations_version is read after the create; a write landing in between is folded in.
severity: minor
resolution: Same as the PATCH response, which recomputes after write. Documented in the godoc.
status: addressed
---
