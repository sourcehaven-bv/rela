---
id: RR-LSZPADV
type: review-response
title: Editable keys rely on checks outside the allowlist
finding: Configure also depends on the trigger-ACL check, the capture check and mayConfigure; an editable-only package delta could still redefine a captured card or drop a host validation.
severity: significant
resolution: 'Addressed in the design: steps carry a trust level; package steps get the trigger-ACL and capture checks per step, and removing host items or loosening host validations is a capability.'
status: addressed
---
