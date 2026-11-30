---
id: RR-JBHJN04
type: review-response
title: Unknown entity type gives an unclear Lua error
finding: entity_dirs lookup is nil for other types and concatenation fails without naming the entity.
severity: minor
resolution: generate_doc_page now raises an error naming the type and entity id.
status: addressed
---

entity_dirs lookup is nil for other types and concatenation fails without naming
the entity.
