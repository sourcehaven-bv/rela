---
id: RR-7GHNDI4
type: review-response
title: Match managed flow run schema checks at startup
finding: Using the raw schema allowed a reserved flow run id prefix to pass doctor
severity: significant
resolution: Reuse the server schema augmentation before policy and flow checks and test triggers-only versus declared flows.
status: addressed
---
