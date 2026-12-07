---
id: RR-3PF1KNY
type: review-response
title: Dropped properties were silent
finding: Properties the live type does not declare were dropped without a trace, so a script would read them as removed.
severity: significant
resolution: Dropped properties are listed in Redacted (is_redacted in Lua); docs updated; pinned in visibility and lua tests.
status: addressed
---
