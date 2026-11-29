---
id: RR-UR0L81B
type: review-response
title: Draft from ref shape may disagree with store record
finding: If the store's recorded shape differs from the ref's shape (unapplied or already-run migrations, or a ref far back), a draft built from the ref can repeat or miss steps that a pending migration file already covers.
severity: significant
resolution: Command loads the store's recorded shape and prints a warning when its hash differs from the ref shape, and lists pending migration files. Steps are idempotent and Resolve chains by name so a repeat is harmless; the warning points to rela migrate gen as the store-based alternative.
status: addressed
---
