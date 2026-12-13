---
id: RR-SASL4CD
type: review-response
title: pg prunes only on create
finding: expired rows with copied content stayed until the next create
severity: significant
resolution: every pg write prunes with SKIP LOCKED; hooks skip expired rows except purge; MaxLifetime caps expiry
status: addressed
---
