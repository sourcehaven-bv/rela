---
id: REV-2MNC03K
type: review-checklist
title: Retrospective review of BUG-4NQ2JF — Implicit default world exists beside declared worlds and shows no faced type
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] The worlds suite and HTTP default-world tests passed, including TestCompiled_NoDefaultBesideDeclaredWorlds and the schema default key tests.

## Manual Review

- [x] The implicit default disappears when worlds are declared. The later schema rule in #1753 requires an explicit default with multiple worlds instead of relying on order.
