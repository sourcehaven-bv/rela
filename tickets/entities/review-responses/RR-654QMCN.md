---
id: RR-654QMCN
type: review-response
title: Relation PATCH and DELETE leaked error text in a 404
finding: Both routes answered every other manager error as 404 relation_not_found with err.Error() as detail, so a store fault leaked SQLSTATE text.
severity: significant
resolution: Not-found is a 404 without detail, typed refusals 422, everything else writeInternalError; tested with a failing store.
status: addressed
---
