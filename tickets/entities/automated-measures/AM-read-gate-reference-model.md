---
id: AM-read-gate-reference-model
type: automated-measure
title: Read gate agrees with a reference model
description: A randomized test compares PermitsReadFace, ReadQuery through the store, FieldVerdicts and SearchFieldScope with a reference model of the read rules in docs/acl-overview.md.
kind: test
location: internal/affordances/refmodel_diff_test.go
status: active
---

Fails when any read path disagrees with the documented union of grants across
global roles, conferred roles, inheritance, faces and `visible:` blocks.
REFMODEL_SEED reruns one failing scenario.
