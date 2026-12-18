---
id: RR-XXXVNRI
type: review-response
title: Non-sqlite stub hides the reason
finding: Returning false and nil would hide that the build has no database.
severity: nit
resolution: The stub returns ErrNeedsSQLite.
status: addressed
---
