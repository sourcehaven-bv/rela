---
id: RR-I1K1GZN
type: review-response
title: Mean can render as -0.00
finding: FloatString keeps the sign of a mean that rounds to zero.
severity: minor
resolution: RollupMean drops the sign of a zero result; pinned in storetest (RSK-6). The records avg is unchanged and out of scope.
status: addressed
---
