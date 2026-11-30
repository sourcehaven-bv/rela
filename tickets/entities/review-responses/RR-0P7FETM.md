---
id: RR-0P7FETM
type: review-response
title: JSON bodies of settings and palette saves have no size cap
finding: 'Security review: pre-existing; a principal with settings:edit can send an unbounded JSON body.'
severity: minor
resolution: 'Addressed: both decoders read through http.MaxBytesReader with a 1 MiB cap.'
status: addressed
---
