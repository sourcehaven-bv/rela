---
id: RR-ZCMJFTD
type: review-response
title: 'The order test passes without the param'
finding: 'The param in the order test removes no row, so the test passes when the param is ignored.'
severity: significant
resolution: 'The test uses a query without a sort and a param that removes a row, and checks the order of the rest.'
status: addressed
---
