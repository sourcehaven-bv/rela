---
id: RR-TP759GL
type: review-response
title: Test gaps on position and empty store
finding: Position refusal was tested for alice only; no empty-store case; no dashboard card on a type that does not hide the field.
severity: minor
resolution: Position covers audrey; TestSearchFieldGate_NoRows; a feature card in TestListVisibilityConflicts gets no warning. A real role_relations as-of handler test is left to BUG-9QQQ83Q, which needs the same fixture.
status: addressed
---
