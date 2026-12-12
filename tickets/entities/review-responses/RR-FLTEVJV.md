---
id: RR-FLTEVJV
type: review-response
title: Load refusal breaks projects on upgrade
finding: Refusing at app build stops every command for a project with a broken rule; in-tree schemas and fixtures may hold such rules.
severity: significant
resolution: 'Plan: rela validate (projectsetup) still reports; run CheckRules over every in-repo schema before merge; messages name rule, clause and type.'
status: addressed
---
