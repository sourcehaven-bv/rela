---
id: RR-9M2YQHM
type: review-response
title: Missing include read as missing schema
finding: errors.Is(ErrNotExist) after loading also matched a missing include file.
severity: significant
resolution: Stat the schema file itself first; only its absence yields an empty shape.
status: addressed
---
