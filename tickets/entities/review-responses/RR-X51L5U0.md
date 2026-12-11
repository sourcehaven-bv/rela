---
id: RR-X51L5U0
type: review-response
title: Pager offers pages past the 10,000-row window
finding: The total can exceed the window, so the pager shows pages the server refuses with invalid_page.
severity: minor
resolution: The SPA pager takes a max-rows bound and stops at the 10,000-row window on a list with several types.
reason: ""
status: addressed
---
