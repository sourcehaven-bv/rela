---
id: RR-MBCLHOY
type: review-response
title: isEntity change alters literal &lt; text on shared paths
finding: Feed and Lua md.from_html now read literal &lt; text as <; only the angle case was tested.
severity: significant
resolution: Pinned with a test for <p>&amp;lt;</p>; godoc and docs/webhooks.md state the trade-off. Feed and Lua tests pass.
status: addressed
---
