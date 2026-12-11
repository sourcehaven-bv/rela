---
id: RR-59HZXG2
type: review-response
title: Reuse reveals whether bytes exist elsewhere
finding: Security review. Skipping the upload when another row holds the same bytes made upload time reveal content on hidden entities.
severity: minor
resolution: Writers no longer reuse any key, so upload time does not depend on other rows.
status: addressed
---
