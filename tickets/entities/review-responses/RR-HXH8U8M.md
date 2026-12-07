---
id: RR-HXH8U8M
type: review-response
title: Unchecked ui blocks pass silently with no UI linked
finding: A build with no UI would accept anything under ui.deck without notice.
severity: significant
resolution: 'Decision 5: CollectConfigWarnings names each unchecked block; warning not error, as an accepted trade-off.'
status: addressed
---
