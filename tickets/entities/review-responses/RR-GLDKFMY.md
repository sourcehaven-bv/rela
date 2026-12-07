---
id: RR-GLDKFMY
type: review-response
title: Summary text echoed unbounded
finding: ParseSummaries split any length and echoed the whole parameter in its error.
severity: minor
resolution: Text over 1 KiB is refused before splitting; errors name a position, not the text; TestListGroups_LongSummaryIsNotEchoed.
status: addressed
---
