---
id: AM-cardinality-inverse-names-relation
type: automated-measure
title: An inverse cardinality finding names its declaring relation
description: An incoming bound reported through an inverse id names the relation that declares it, in the message and in a separate field.
kind: test
location: internal/schema (TestCardinalityViolationMessage); internal/mcp (TestHandleAnalyzeCardinality_IncomingUsesInverseLabel)
status: proposed
---

The message for an incoming bound used only the inverse id\, so the operator
could not find the `min_incoming` in the schema. RelationType is now always the
declaring relation and Inverse carries the inverse id; the tests pin both the
fields and the message.
