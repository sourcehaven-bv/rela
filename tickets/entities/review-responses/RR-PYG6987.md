---
id: RR-PYG6987
type: review-response
title: Live updates missing for the new route
finding: liveList is keyed by plural and the SPA subscribes with liveListPath(config.entity).
severity: significant
resolution: 'In scope: a live shape for _lists/{id}/rows in notify mode with its own query-key allowlist (q refused) and the heavy flag. The list page subscribes in notify mode only, so delta support is not needed. TestParseLivePath_ListRows; the SPA invalidates the list on a change to any member type.'
status: addressed
---
