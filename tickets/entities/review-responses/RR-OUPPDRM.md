---
id: RR-OUPPDRM
type: review-response
title: Change between first fetch and baseline is lost
finding: Watch only called round on change, so a write between the UI's first read and the baseline was absorbed.
severity: significant
resolution: Watch runs a first round with every key after the baseline (TestWatch_RoundsResolveIdentityAfresh).
status: addressed
---
