---
id: RR-3GFBLC6
type: review-response
title: git failures read as missing file
finding: TreeFS mapped every cat-file error to ErrNotExist, so a timeout made the ref schema look empty and --write drafted against nothing.
severity: significant
resolution: lookup uses git ls-tree; only an absent entry is ErrNotExist, other git errors propagate.
status: addressed
---
