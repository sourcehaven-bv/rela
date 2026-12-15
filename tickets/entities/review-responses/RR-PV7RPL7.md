---
id: RR-PV7RPL7
type: review-response
title: Condition on a visible:-hidden property leaks its value
finding: Row visibility discloses the condition's outcome, and propmatch on a redacted row disagrees with the store. Refuse a condition property any visible:/ceiling can hide, or judge on the raw row only.
severity: significant
resolution: The load refuses a condition on a property that the role's visible block or a client ceiling hides.
status: addressed
---
