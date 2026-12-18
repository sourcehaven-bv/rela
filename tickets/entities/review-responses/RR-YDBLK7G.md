---
id: RR-YDBLK7G
type: review-response
title: Batch dry-run error names no entity
finding: judgeRows returned the ValidateCreate error bare, so writeBatchError named no operation for a batch with relations.
severity: significant
resolution: 'judgeRows wraps it in BatchOpError{Kind: entity, Index: i}.'
status: addressed
---
