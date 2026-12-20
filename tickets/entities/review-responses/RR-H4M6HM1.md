---
id: RR-H4M6HM1
type: review-response
title: Readable siblings decide whether a renumber runs
finding: Two callers who see different siblings can get different outcomes for the same write, and renumbering only readable edges can tie with a hidden edge's value.
severity: minor
reason: 'This matches the move path: refusing on hidden siblings would reveal that a hidden edge exists, which is the stronger secret. A tie only affects ordering among edges the caller cannot see, as a move''s densify already does.'
status: wont-fix
---
