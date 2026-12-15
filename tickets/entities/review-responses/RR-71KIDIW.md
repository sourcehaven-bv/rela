---
id: RR-71KIDIW
type: review-response
title: Negated traversal over a hidden row
finding: not related(...) used to fail for such a user and now passes when the related row is hidden.
severity: minor
resolution: 'Same rule as for a plain grant: a hidden row is nonexistent. The guide says so and an HTTP test covers both directions.'
status: addressed
---
