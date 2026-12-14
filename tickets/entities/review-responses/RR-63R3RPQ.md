---
id: RR-63R3RPQ
type: review-response
title: A plain write entry silently overrides a conditional one
finding: normalizeRowGrants moves plain entries before the overlap check, so the check misses them.
severity: significant
resolution: unconditionalTwin also compares moved entries. Case added to TestRowGrants_Load.
status: addressed
---
