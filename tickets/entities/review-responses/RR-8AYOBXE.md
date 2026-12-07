---
id: RR-8AYOBXE
type: review-response
title: Field gate order on ungated handles
finding: 'Design review: ErrRowOp text could depend on a hidden value on handles that skip the field gate.'
severity: significant
resolution: Gated handles (MCP on rela-server, scheduled Lua) check the stored value first; pinned by TestRowOps_FieldGateRefuses. Ungated handles act for the operator.
status: addressed
---
