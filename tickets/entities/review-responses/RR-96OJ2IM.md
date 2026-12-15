---
id: RR-96OJ2IM
type: review-response
title: A template default gets past the check before a create
finding: CheckLinkedRelation judged the new row without its template defaults. A rule that refuses the stored row then left a CalDAV or llm entity without its edge when the caller may not delete it.
severity: significant
resolution: rowToCreate applies the template, also for CreateLinked and CreateBatch. TestRelationRules_TemplateDefaultsAreJudged covers all three. The guide describes the remaining trigger case.
status: addressed
---
