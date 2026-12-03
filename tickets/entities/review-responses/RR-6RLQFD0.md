---
id: RR-6RLQFD0
type: review-response
title: Ref without schema.yaml or with old syntax
finding: A ref predating the project has no schema.yaml; an old ref may use config syntax that current validation rejects.
severity: minor
resolution: Missing file at ref is treated as an empty shape (everything added). Ref schema loads via LoadWithoutMigrationCheck; parse errors are reported with the ref name.
status: addressed
---
