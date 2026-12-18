---
id: RR-AIDF7UV
type: review-response
title: Current SPA shows an along tab unscoped
finding: PageView.vue passes pageScope only for scope === 'relation'; an 'along' tab would list every readable row of the type.
severity: significant
resolution: frontend PageView passes pageScope for scope 'along'; relationOrder treats an along tab as never relation-ordered. A rela-deck PR repeats the change.
status: addressed
---
