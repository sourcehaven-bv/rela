---
id: RR-9BS60WR
type: review-response
title: 'Security review: an unmet condition hides a missing permission'
finding: 'EnforceUpdate stopped at the first failed when: condition. A guarded move on another property of the same row was then not reported, and the planner treats an unmet condition as something that a later change may satisfy.'
severity: significant
resolution: EnforceUpdate goes on after an unmet condition and returns any other error first. Tested with the condition before and after the guarded property.
status: addressed
---
