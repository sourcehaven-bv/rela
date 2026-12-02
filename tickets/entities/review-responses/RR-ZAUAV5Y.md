---
id: RR-ZAUAV5Y
type: review-response
title: Lineage read inside Tx can starve the postgres pool
finding: The in-Tx read used the recorder's own pool connection while the Tx held another.
severity: significant
resolution: Lineage is read before the Tx (preDeleteLineage), as ReplaceRelations does.
status: addressed
---
