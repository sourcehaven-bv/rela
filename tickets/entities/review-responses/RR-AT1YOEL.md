---
id: RR-AT1YOEL
type: review-response
title: 'Design: Changing reset and changing it back can reuse a purged number'
finding: The counter key includes the period, so another reset uses another key that does not know the purged numbers.
severity: significant
resolution: Acceptance criterion 4 now holds only while reset stays the same. The limit is documented and out of scope.
status: addressed
---
