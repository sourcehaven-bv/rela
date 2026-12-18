---
id: RR-65M9YMP
type: review-response
title: Comment of redactEntityFields says the body is cleared
finding: The comment says the body is cleared when a property is hidden. The code clears it only when a property named body is hidden, which config validation rules out.
severity: nit
reason: The comment is older than this fix and the fix does not depend on it.
status: wont-fix
---
