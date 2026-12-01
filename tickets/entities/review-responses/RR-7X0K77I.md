---
id: RR-7X0K77I
type: review-response
title: Search field scope is not covered by fieldVerdicts
finding: 'Search applies visible: through SearchFieldScope compiled into SQL; a value-dependent ref verdict cannot lower so hits could carry the rows value.'
severity: significant
resolution: SearchFieldScope gates every rows property with refs for every grant so search hits never carry it; rows values are not indexed.
status: addressed
---
