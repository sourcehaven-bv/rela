---
id: RR-7HM531M
type: review-response
title: Comment content hook fails open when nil
finding: authorizeContentWrite skipped the check when contentDenial was nil.
severity: minor
resolution: The nil check is gone. newCommentsHandler always sets the hook and the field doc says so.
status: addressed
---
