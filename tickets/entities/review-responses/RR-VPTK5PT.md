---
id: RR-VPTK5PT
type: review-response
title: A changed changeset is not always noticed
finding: A rename, a stale mark or a purge of an earlier change leaves the last number alone, so the session plans on old changes.
severity: significant
resolution: The changeset has a revision that every change raises. Append compares it and the session reloads.
status: addressed
---
