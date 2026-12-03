---
id: RR-CUKGW5E
type: review-response
title: Schema read twice and context-less log
finding: h.schema() called twice; slog.Error dropped ctx.
severity: minor
resolution: One schema snapshot; slog.ErrorContext with the edge.
status: addressed
---
