---
id: RR-5UJI8W0
type: review-response
title: pgstore field grant When skips the shape check
finding: pgstore renders field-grant When queries inline without CheckEndpointShape, so an over-cap depth is still clamped there while other backends refuse it.
severity: significant
resolution: validateGateQueries now shape-checks every grant When; storetest field-scope case pins the refusal on every backend.
status: addressed
---
