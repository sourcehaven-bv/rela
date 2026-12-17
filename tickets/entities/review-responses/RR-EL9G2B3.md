---
id: RR-EL9G2B3
type: review-response
title: 'Second security review: creating one face lets a relation grant a write on another face'
finding: When the selection created one face of an entity, the triggers of its relations judged every face on the open transaction. A relation in the selection could then grant the update of a stored face.
severity: significant
resolution: triggerWrites decides per row. A stored row is judged on the state from before the transaction. The faced case in internal/appbuild/changesetapply_test.go fails without the fix.
status: addressed
---
