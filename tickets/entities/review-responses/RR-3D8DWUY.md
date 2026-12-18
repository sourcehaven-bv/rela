---
id: RR-3D8DWUY
type: review-response
title: ValidateCreate row carries a dry-run id
finding: With SkipIDGeneration the row id is <prefix>DRYRUN or the caller's manual id, which ownFamilySources would read as the new entity's stored faces.
severity: minor
resolution: judgedNewRow and judgeRows clear the id and set the request face before judging.
status: addressed
---
