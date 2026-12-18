---
id: RR-6W6KVTK
type: review-response
title: Nothing re-checks the rules after a web API create
finding: The plan assumed the relation write after the create judges the stored row. The web API handle is not field gated, so checkRelationOp returns nil; the pre-write gate is the only check and hook-set values are never judged there.
severity: significant
resolution: 'Threat model corrected: the gate before the write is the only rule check on this path, so it now judges the full row. Hook-set values are documented as not judged before the write on every create path (GUIDE-acl-security).'
status: addressed
---
