---
id: RR-JESWS57
type: review-response
title: rela.oauth changes the stored token
finding: access_token can refresh and invalidate clears the token that rela holds.
severity: minor
resolution: Kept, because a script that uses http needs it and the operator grants it per script. Documented as an exception.
status: addressed
---
