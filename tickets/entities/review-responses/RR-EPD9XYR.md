---
id: RR-EPD9XYR
type: review-response
title: HTTP analyze drops per-entity findings on a non-world face
finding: 'violationIssues resolves each violator by bare id in the reader''s world and drops one that is not served; it never uses v.Face. A per: entity finding on a concept-only entity vanishes and per: face findings collapse.'
severity: significant
resolution: violationIssues resolves each finding at entity.Ref{ID, Face} from v.Face and sets AnalysisIssue.Face; TestAnalyze_FacedValidationViolators and TestAnalyze_PerEntityValidationOnReadableRow pin it.
status: addressed
---
