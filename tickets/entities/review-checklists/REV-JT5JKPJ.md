---
id: REV-JT5JKPJ
type: review-checklist
title: Retrospective review of BUG-NWQA0E — frontmatter.Split drops the trailing newline of a final block-scalar property
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] TestSplit passed, including the final block scalar case.

## Manual Review

- [x] Reviewed #1525. The final YAML line retains the terminator required by clip chomping.
