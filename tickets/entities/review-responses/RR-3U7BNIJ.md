---
id: RR-3U7BNIJ
type: review-response
title: Unknown deployers get no warning before the UI leaves rela-server
finding: Self-hosters who read neither docs nor notes would lose the UI on upgrade.
severity: significant
resolution: rela-server logs a deprecation line at start when it serves the UI; TKT-ZKO3QA8 is gated on a release that shipped it.
status: addressed
---
