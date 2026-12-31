---
id: RR-HVDQN1Y
type: review-response
title: Restrict relation batches to selected rows
finding: Preloading excluded candidates could let an unrelated strict fault abort the rule
severity: significant
resolution: Collect rows after selectors and assertions. Keep Lua serial. Assert the selected refs in a regression test.
status: addressed
---
