---
id: RR-6GNEGP3
type: review-response
title: ParseBool too loose
finding: 'strconv.ParseBool made becomes: 1 match true.'
severity: minor
resolution: Only true and false in any case match a bool; test added.
status: addressed
---
