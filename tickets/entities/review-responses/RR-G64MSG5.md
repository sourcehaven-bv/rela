---
id: RR-G64MSG5
type: review-response
title: 'Design: MountAPI wording and _config auth test'
finding: The design must state how the _config route is mounted and pin auth before moving it.
severity: significant
resolution: dataentry mounts _config in UI.MountAPI on the same inner mux; added tests that pin auth and the JSON.
status: addressed
---
