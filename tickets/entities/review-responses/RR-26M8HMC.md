---
id: RR-26M8HMC
type: review-response
title: Not every branch of the field check has a test
finding: 'No test covers a body change refused on an existing target, the unset path of a fields: all copy, or the Allowed flag of a copy offer under the field gate.'
severity: minor
reason: The create, update, guarded, recheck and computed paths are covered at both layers, and the body and unset branches reuse checkContentWrite and checkFieldWrite, which their own tests pin; the rest can follow with the next copy change.
status: deferred
---
