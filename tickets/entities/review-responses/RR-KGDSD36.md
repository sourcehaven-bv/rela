---
id: RR-KGDSD36
type: review-response
title: A failed assembly on SQLite keeps the database open
finding: When assembling the services fails on SQLite, nothing closes the database. Its lock stays held, so a new attempt in the same process is refused.
severity: minor
status: addressed
resolution: The recipe closes the database when the assembly fails. Tested in TestFailedAssemblyFreesTheDatabase.
---
