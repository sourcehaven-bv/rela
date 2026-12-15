---
id: BUG-ND4R66J
type: bug
title: A filter or sort can use a field that a conferred role hides
description: A filter or sort could use a property that a role from role_relations hides, when a global role reads another face of the type.
priority: medium
effort: xs
why1: FieldVisibleOnEveryRow looked only at global roles once one of them read the type.
why2: It assumed that a local role adds no readable faces beside a global reader.
why3: The read gate later learned to add the faces a conferred role reads, and this check kept the old assumption.
why4: The check described the read gate in its own words instead of following its rules.
why5: No test compared the check with the faces the gate admits for a conferred role.
prevention: The check now asks for every role that can admit a row and each face it reads, so it follows the gate. TestFieldVisibleOnEveryRow_ConferredRoleHides pins the case.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

A global role reads one face of a type. A role from `role_relations` reads the
other faces and hides a property with `visible:`. The list then accepted a
filter or a sort on that property, so the result could tell something about a
value that the response leaves out. The value itself was never returned.

Fixed with TKT-3X3P163, which rewrote the check.
