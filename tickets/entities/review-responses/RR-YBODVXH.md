---
id: RR-YBODVXH
type: review-response
title: Probe skip keyed on an audit ctx marker
finding: withAffordanceProbe suppresses audit; using it to skip a refusal turns an audit flag into a bypass.
severity: significant
resolution: The checker is called from writeCopy after planCopy. The probe never reaches writeCopy, so no ctx branch is needed.
status: addressed
---
