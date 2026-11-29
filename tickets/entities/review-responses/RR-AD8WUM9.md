---
id: RR-AD8WUM9
type: review-response
title: Integer rows sum uses the numerator
finding: 'RowsValue returned sum.Num().Int64(): a soft-invalid fractional cell in an integer field gave a wrong total, and large sums overflowed silently.'
severity: significant
resolution: An integer sum skips non-integer cells and has no value past int64. Tests for both.
status: addressed
---
