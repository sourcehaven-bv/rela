---
id: RR-7KI072B
type: review-response
title: bypass_acl non-widening not pinned for detach_file
finding: The guide says rela.bypass_acl does not widen rela.detach_file, but no test pinned it.
severity: minor
resolution: Added TestDetachFile_BypassDoesNotWiden.
status: addressed
---
