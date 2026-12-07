---
id: RR-WILAMBQ
type: review-response
title: Size backfill would rewrite attachments at startup
finding: 'Design: a NOT NULL size column backfilled by UPDATE rewrites the table inside the startup migration lock.'
severity: significant
resolution: Migration 0054 adds only nullable object_sha256/object_size and a NOT VALID check; the generated sha256 stays for table rows. No rewrite, old binaries stay valid.
status: addressed
---
