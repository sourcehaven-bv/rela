---
id: RR-J9GVMTT
type: review-response
title: No single config read seam
finding: readACLPolicy, loadMetamodel and about sixteen CLI and docs callers read acl.yaml and schema.yaml from disk directly, so validate, who-can and migrate gen could judge different config than the server enforces.
severity: critical
resolution: 'Addressed in the design: every config read goes through one pipeline result per generation; remaining direct callers are pinned by an archguard allowlist with reasons.'
status: addressed
---
