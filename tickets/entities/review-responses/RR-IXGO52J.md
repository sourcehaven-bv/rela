---
id: RR-IXGO52J
type: review-response
title: Two calls can plan against the same earlier ops
finding: Append does not check whether the changeset grew, so two patches can store the same base.
severity: critical
resolution: 'Append takes the revision of the changeset that was planned against and returns ErrChanged; the writer plans again.'
status: addressed
---
