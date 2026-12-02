---
id: RR-VOAA5RE
type: review-response
title: Tarball publish with OIDC is unverified
finding: A dry run skips the OIDC exchange and signing.
severity: minor
resolution: The job checks npm >= 11.5.1; the first stable tag is the live check (dist.attestations and npm audit signatures).
status: addressed
---
