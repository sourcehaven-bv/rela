---
id: RR-D7ZLET6
type: review-response
title: Inconsistent config rules for duplicates and single-type expansion
finding: Dedup-with-warning differs from other config mistakes; requiring two types breaks startup when a variant is removed.
severity: nit
resolution: A duplicate type is a load error. One type after expansion is a single-type list.
status: addressed
---
