---
id: RR-W1TX9OX
type: review-response
title: The sqlite tables of soft-deleted rows lose the column
finding: sqlitestore copies explicit column lists to marked_entities and marked_relations.
severity: significant
resolution: Both tables and lists get the column, with a mark and restore test.
status: addressed
---
