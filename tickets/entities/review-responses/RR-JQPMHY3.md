---
id: RR-JQPMHY3
type: review-response
title: Six untagged database suites run in no CI job
finding: pgaudit, pglease, pgpiles, pgproposals, pgrecords and pgmigstate skip without a database and no CI step runs them. Some check that tenants stay apart.
severity: significant
resolution: The postgres job runs them and fails on a skip. The guard finds tests that read RELA_TEST_DATABASE_URL.
status: addressed
---
