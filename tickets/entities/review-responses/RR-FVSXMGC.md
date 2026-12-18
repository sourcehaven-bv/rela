---
id: RR-FVSXMGC
type: review-response
title: A line of exactly 64 KiB was marked as cut
finding: The reader reports a full buffer also when only the line ending is left.
severity: minor
resolution: The buffer has room for the line ending and the length is compared. TestReadLines_LimitIsExact pins it. The cut also respects characters now.
status: addressed
---
