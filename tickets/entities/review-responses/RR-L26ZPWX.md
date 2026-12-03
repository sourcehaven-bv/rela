---
id: RR-L26ZPWX
type: review-response
title: Guard role walk not pinned by budget test
finding: Budget test used global assignments only, so a per-row role-relation walk would not show.
severity: significant
resolution: Test policy now has role_relations and inherit_roles_through; primeVerdicts already primes local roles; calls equal at 10 and 50 rows.
status: addressed
---
