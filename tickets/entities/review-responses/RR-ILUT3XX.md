---
id: RR-ILUT3XX
type: review-response
title: Listed path inside a nested project not detected
finding: The walk checks descendants only\; templates/proj/entities with templates/proj/schema.yaml passed. Hard links also pass.
severity: minor
resolution: Ancestors up to templates/ are checked for project markers. Hard links need local write access\; same premise as the swap finding.
status: addressed
---
