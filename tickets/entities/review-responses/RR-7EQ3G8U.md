---
id: RR-7EQ3G8U
type: review-response
title: 'Design review: unaudited writes invisible to the exactness check'
finding: Data migrations and imports change values with no audit record, so values could be credited to the wrong user.
severity: critical
resolution: Values now come only from the audited write itself, so unaudited writes cannot be attributed.
status: addressed
---
