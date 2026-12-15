---
id: RR-P0MDXM3
type: review-response
title: Guard ignores step conditions and the matrix
finding: Removing a matrix part or mistyping a step condition stops the tests, while the guard and the required check stay green.
severity: significant
resolution: The guard evaluates each step for each matrix part, expands the matrix selection and compares test names. The partial allowlist is gone.
status: addressed
---
