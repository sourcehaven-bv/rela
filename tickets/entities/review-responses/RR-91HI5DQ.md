---
id: RR-91HI5DQ
type: review-response
title: 'Registry pauses workers at zero windows'
finding: 'releaseWindow was never called.'
severity: significant
resolution: 'Window-close hook calls releaseWindow and Stop; retain calls Start.'
status: addressed
---
