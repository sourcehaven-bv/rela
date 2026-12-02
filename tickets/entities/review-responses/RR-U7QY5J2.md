---
id: RR-U7QY5J2
type: review-response
title: Dispatch from a branch gives wrong provenance
finding: A workflow_dispatch from develop records develop's ref and sha in the provenance and is refused by a tag-only environment.
severity: significant
resolution: Both npm jobs run only when github.ref is refs/tags/<released tag>. Docs say to dispatch with --ref vX.Y.Z.
status: addressed
---
