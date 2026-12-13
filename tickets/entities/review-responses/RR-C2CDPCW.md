---
id: RR-C2CDPCW
type: review-response
title: Check and write read different snapshots
finding: Rereading the source by Ref lets a concurrent edit land between the check and the copy.
severity: significant
resolution: The check runs on the source entity the copy writes from. A same-entity source is raw and is redacted once for the caller; a cross-entity source is already gated and is passed as is.
status: addressed
---
