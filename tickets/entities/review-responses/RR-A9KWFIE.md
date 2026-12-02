---
id: RR-A9KWFIE
type: review-response
title: First publish and trusted-publisher setup ordering
finding: Every stable tag fails until a manual first publish and the publisher setup are done; the manual version is unspecified.
severity: significant
resolution: Jobs are gated on vars.NPM_PUBLISH == 'true'. The setup steps name 0.1.0 for the manual publish and revoke its token afterwards.
status: addressed
---
