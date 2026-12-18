---
id: RR-5Q3WG01
type: review-response
title: Disk and database refusals look the same
finding: The layered loader reads disk first and both sources returned the same RenamedError, so a caller could not tell which one to fix.
severity: significant
resolution: configsql returns rootfs.ErrRenamedStored, which still matches ErrRenamedFile; localbackend.IsOldConfigInDatabase checks it, and RenameOldConfig refuses an old name on disk.
status: addressed
---
