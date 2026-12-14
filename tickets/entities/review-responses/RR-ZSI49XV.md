---
id: RR-ZSI49XV
type: review-response
title: SQLite upgrade ignored earlier renames
finding: The v45 backfill took updated_at. A SQLite rename before v45 left updated_at alone, so a record renamed before the upgrade still opened the past of an older record with that id.
severity: significant
resolution: The backfill also takes the last rename version and the last id retired into the id. Postgres uses the retired id too. Tests cover both. The remaining case is in BUGA-HV4J3L4 and the guide.
status: addressed
---
