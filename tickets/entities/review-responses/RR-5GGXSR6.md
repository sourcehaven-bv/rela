---
id: RR-5GGXSR6
type: review-response
title: related() rules never pass on a named-face source
finding: ruleTraversals reports a LoadError for faced rows, so such a guard would refuse every copy from a draft face.
severity: significant
resolution: Assembly refuses a guard rule whose conditions use related() when the copy reads a named face.
status: addressed
---
