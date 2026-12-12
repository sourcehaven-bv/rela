---
id: RR-N1QKD8Q
type: review-response
title: Packaged sqlite projects cannot use sandbox.read
finding: Templates kept only in the database have no host path\; exports and rela validate fail with no such file.
severity: significant
resolution: Out of scope by design decision. Error now says sandbox.read needs the files on disk\; docs state packaged projects cannot list database-only templates yet.
status: addressed
---
