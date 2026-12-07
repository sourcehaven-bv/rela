---
id: BUG-SBHCMLD
type: bug
title: Global face-scoped read grant hides faces a conferred role grants
description: A global role reading only some faces of a type makes readQuery return AllowAll for those faces without consulting conferred roles; other faces those roles grant are refused.
priority: high
effort: s
why1: readQuery returns AllowAll with the global roles' faces as soon as any global role reads the type; it never looks at conferred roles for the other faces.
why2: Before faces a global read covered every row of the type, so returning early was exact. FEAT-9CD2MX (#1452) made a global grant cover only some faces and kept the early return.
why3: The faces change was tested with hand-picked cases. None combined a face-scoped global grant with a conferred grant on another face.
why4: The rule that grants add up (DEC-RG878) had no test that checks it over combinations of grant sources.
why5: The read gate has several code paths (global and conferred; single row and list) but no single reference model they are all checked against.
prevention: 'TestReadGate_AgreesWithReferenceModel checks the read gate (rows, faces and visible: fields, single and list paths) against a reference model written from docs/acl-overview.md on 1,500 random policies and graphs. A new grant source or rule must be added to the model.'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

A global role that reads only some faces of a type hides the other faces from a
user who holds a conferred role that reads them.

Repro: bob holds global `reader` (`read: [policy@published]`) and owns POL-1;
`owns` confers `author` (`read: [policy]`). PermitsReadFace for the draft of
POL-1 returns false, and ReadQuery returns `AllowAll` with `Faces: [published]`,
so list reads hide the draft too.

Roles add up (DEC-RG878), so bob must read the draft.

Found by a randomized differential test against a reference model of the read
gate (92 refused rows over 1,500 random scenarios). Access is denied, not
leaked.
