---
id: RR-HWK25GB
type: review-response
title: 'Claim check: a later change can build on a value taken out of a create'
finding: When the reviewer removed a value from a create, a later patch that was based on that value was still accepted.
severity: significant
resolution: chainCreate compares the first patch with what the create gives, including its template. Tested for a property and for the body.
status: addressed
---
