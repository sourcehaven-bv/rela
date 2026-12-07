---
id: RR-C8JY3FM
type: review-response
title: Deprecation line bypassed structured logging
finding: A bare stderr line is missed by filters keyed on level=.
severity: minor
resolution: Logged with slog.Warn, so it carries a level.
status: addressed
---
