---
id: RR-0803TMM
type: review-response
title: Hidden script error drops the cause
finding: After Ctrl-C errors.Is(err, context.Canceled) failed; binding diagnostics are hidden too.
severity: minor
resolution: 'A cancelled run now wraps ctx.Err(). Binding messages stay hidden by default: gopher-lua gives no reliable way to tell them from script error() text; --show-values shows them.'
status: addressed
---
