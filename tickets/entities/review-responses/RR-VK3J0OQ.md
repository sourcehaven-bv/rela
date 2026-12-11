---
id: RR-VK3J0OQ
type: review-response
title: Unknown-role refusal untested for screenshot and page
finding: The errUnknownRole retry rows were deleted and no docssite test pinned requireKnownRole in SharedProject.Site.
severity: significant
resolution: TestCapturer_UnknownRoleRefusedBeforeBrowser covers Capture and Inspect with a stub UI and a browser that fails if reached; a mutation removing the check fails it.
status: addressed
---
