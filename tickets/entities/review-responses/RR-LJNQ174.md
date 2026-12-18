---
id: RR-LJNQ174
type: review-response
title: Failed check reads as not stored
finding: Any failure of the check after an unchanged row became fs.ErrNotExist, so RenameOldConfig reported nothing to rename.
severity: significant
resolution: Only a missing row gives ErrNotStored; other errors are wrapped and returned. Tested with a cancelled context.
status: addressed
---
