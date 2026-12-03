---
id: RR-TU54A9L
type: review-response
title: Line-separator names and unquoted cleanup lines could inject a step
finding: 'U+2028/U+2029 passed the name check and the cleanup comment lines wrote names unquoted (CISO review on #2746).'
severity: critical
resolution: CheckDraftNames refuses control chars and U+2028/U+2029 in all shape names; Generate calls it; commented step lines quote names; tests added.
status: addressed
---
