---
id: RR-EOUGJ78
type: review-response
title: Headless Server CI job duplicates other jobs
finding: The job now builds rela-server like the Test and cross-compile jobs do.
severity: nit
reason: 'Kept: it builds every OS for the sqlite and postgres tags, which cross-compile does not, and runs the client contract. Renaming it would change a check name for no gain.'
status: wont-fix
---
