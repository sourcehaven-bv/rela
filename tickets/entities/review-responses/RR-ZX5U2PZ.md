---
id: RR-ZX5U2PZ
type: review-response
title: Header-identity deployments ignore the baseline
finding: 'Without a JWT gate there is no verified principal type, so writes: propose has no effect on API callers.'
severity: significant
resolution: rela-server warns at startup and the documentation states it.
status: addressed
---
