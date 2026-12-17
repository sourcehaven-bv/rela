---
id: RR-HTUDH1Q
type: review-response
title: Rendered attachments and some write paths
finding: attach-render records were not stamped, and the suites skipped the relation swap, a proposed conversion, a denied write, a cascade and a queued delete job.
severity: minor
resolution: The record is stamped. TestStamp_AttachRendered covers it, and each of the other cases has a test.
status: addressed
---
