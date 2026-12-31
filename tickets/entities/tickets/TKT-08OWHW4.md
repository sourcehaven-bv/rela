---
id: TKT-08OWHW4
type: ticket
title: Split the counting store decorator into read groups
kind: chore
priority: medium
effort: s
completed: "2026-12-24"
status: done
---

## Description
Part of TKT-N0IKN9. `storetest.Counting` declares 31 exported methods. Move the
counted entity reads, relation reads and graph queries, and the counter readout,
onto their own types, which `Counting` embeds. Its method set and its counts
stay the same, and the plimsoll exception goes away.
