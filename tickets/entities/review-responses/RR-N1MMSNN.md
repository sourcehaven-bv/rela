---
id: RR-N1MMSNN
type: review-response
title: Bad stored rows block unrelated writes
finding: A file hand-edited past max made every later update of any property fail with 422, confirmed end to end.
severity: significant
resolution: A rows structure error on a property the write leaves unchanged becomes a warning (rowsShapeAsWarning); a write that changes the rows is still refused. Unit test and guide note.
status: addressed
---
