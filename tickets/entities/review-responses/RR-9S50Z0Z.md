---
id: RR-9S50Z0Z
type: review-response
title: Edits of a completed to-do refused when the completion time is hidden
finding: '[security] A completed to-do without a readable completion time and without a due date is served with the current time as COMPLETED. The comparison rendered a newer time, so an unchanged to-do looked changed and every edit was refused. Found by both reviewers.'
severity: significant
resolution: When the caller sees no stored completion time, COMPLETED on an already completed to-do counts as resent. TestCalDAV_ResentInventedCompletionTime pins it, also for a visible but empty completion time.
status: addressed
---
