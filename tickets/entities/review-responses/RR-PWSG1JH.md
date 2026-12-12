---
id: RR-PWSG1JH
type: review-response
title: No script-path tests for hidden property or field-write denial
finding: 'TestDetachFile_Refusals did not cover a property hidden by visible: or a property the role may not change; only the HTTP route tested those gates.'
severity: minor
resolution: Added TestDetachFile_FieldGates (hidden and non-writable property).
status: addressed
---
