---
id: RR-85CONB1
type: review-response
title: A failed relation read identifies an entity with a hidden edge
finding: '[security] The per-entity error named the entity, the hidden far type and the store error over HTTP and MCP.'
severity: significant
resolution: A failed read discards the rule's results and gives one fixed message per rule; the cause is logged. Tests cover a faulting graph and a gated reader.
status: addressed
---
