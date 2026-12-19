---
id: RR-F0Y8OXT
type: review-response
title: Namespaced migration names clash with datamigration rules
finding: MigrationName rejects a slash, LoadDir orders by name only, and each file embeds whole-project shape projections a package author cannot produce.
severity: significant
reason: Deferred to the start of phase 4 (TKT-ASZIHRC). The config pipeline does not install package data. Before adding data migrations we need ordering and state per namespace and a projection limited to the package because its author cannot predict the host project's full schema.
status: deferred
---
