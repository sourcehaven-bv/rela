---
id: RR-K71TVWB
type: review-response
title: Expansion counts against MaxCondRelations silently
finding: An untyped union counts one relation leaf per target type; the too-large error did not say so.
severity: minor
resolution: The too-large reason now says a related() without type= counts once per target type.
status: addressed
---
