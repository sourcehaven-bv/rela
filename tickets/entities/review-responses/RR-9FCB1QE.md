---
id: RR-9FCB1QE
type: review-response
title: describeDetachFailure branches untested
finding: ErrBusy / FieldWriteError / ValidationError / ErrNotFound / default had no test.
severity: significant
resolution: Added TestDescribeDetachFailure covering every branch and checking no internal error text leaks.
status: addressed
---
