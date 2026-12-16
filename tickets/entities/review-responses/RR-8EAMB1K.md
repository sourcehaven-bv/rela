---
id: RR-8EAMB1K
type: review-response
title: Folder without a database is an error
finding: openExistingDatabase returns ErrNoDatabase for a folder without a database.
severity: minor
resolution: RenameOldConfig maps it to false and no error.
status: addressed
---
