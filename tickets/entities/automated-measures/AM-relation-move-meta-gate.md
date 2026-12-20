---
id: AM-relation-move-meta-gate
type: automated-measure
title: A relation move passes the relation meta gate for the order key
description: A move or the renumber after an explicit order write is refused when an affected source's grant does not allow rewriting its edge, on the data-entry and the field-gated handle.
kind: test
location: internal/entitymanager/move_meta_gate_test.go; internal/entitymanager/renumber_gate_test.go; internal/httpapi/relation_renumber_acl_test.go
status: active
---
