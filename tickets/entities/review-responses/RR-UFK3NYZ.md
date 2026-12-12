---
id: RR-UFK3NYZ
type: review-response
title: Picker wiring and package boundaries
finding: validator and analysis may not import worlds; pass the picker from the wiring sites and reject a nil picker in the constructors.
severity: minor
resolution: store.EntityRows plus a required EntityRowPicker in validator.New and analysis.Deps; appbuild.EntityRowPicker and MetaEntityRowPicker are the wiring recipes; arch-lint clean.
status: addressed
---
