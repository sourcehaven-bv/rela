---
id: RR-6Q37GDI
type: review-response
title: Counting hides the grouped fallback's reads
finding: Counting.GraphGroupHeaders counted one read even when the fallback scanned the store.
severity: significant
resolution: Counting forwards only to a native GroupPager and runs the fallback through itself; sqlite budget test pins the native read as scale-free.
status: addressed
---
