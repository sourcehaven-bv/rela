---
id: RR-PLQVYJM
type: review-response
title: Unmigrated legacy dates drop out once a condition lowers
finding: RFC 3339 strings and non-midnight time.Time values are read by Go but not by OrderDate, so list conditions, list_entities, desktop notifications and rollup along nodes stop matching them until migrated.
severity: significant
resolution: 'In-repo projects scanned: every tickets/ date is already YYYY-MM-DD and docs-project has no date property, so no migration is needed here. GUIDE-mcp-server and GUIDE-data-migration tell operators to run canonicalize_dates; the PR body carries the upgrade note. Writes store the canonical form from now on.'
status: addressed
---
