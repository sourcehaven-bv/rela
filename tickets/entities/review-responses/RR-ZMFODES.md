---
id: RR-ZMFODES
type: review-response
title: Configure editor cannot place Analysis
finding: 'The Configure navigation editor (NavigationView.vue kind picker, configure/models.ts kinds) offers Search and Settings but would not offer analysis: so the new key is unreachable from the UI and may be dropped on save.'
severity: significant
resolution: Plan adds analysis to both kind lists and checks configedit's navigation allowlist accepts the key.
status: addressed
---
