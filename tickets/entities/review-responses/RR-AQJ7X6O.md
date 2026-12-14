---
id: RR-AQJ7X6O
type: review-response
title: RELA_DATAENTRY_USER was ignored in silence
finding: With only the old variable set the server ran as an unknown user and the desktop as the OS user.
severity: significant
resolution: 'rela-server and the desktop refuse to start and name the new variable. Test: TestCheckRenamedEnv.'
status: addressed
---
