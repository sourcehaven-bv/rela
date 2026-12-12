---
id: RR-7GB4V77
type: review-response
title: Audit assertion in detach test was vacuous
finding: TestDetachFile_ActionRemovesTheFile accepted any update record on AUD-1 and the attach in setup already wrote one.
severity: significant
resolution: 'The test now counts update records before and after: exactly one more after the detach and none for a no-op detach.'
status: addressed
---
