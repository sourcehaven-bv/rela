---
id: RR-D6Y3CYX
type: review-response
title: rela-deck builds with the headless tag
finding: go build -tags headless ./cmd/rela-deck compiles and exits 1 at start.
severity: minor
resolution: It fails closed at start. A build constraint would make the CI headless vet step fail on a package with no files; no build uses that tag for rela-deck.
reason: It fails closed at start. A build constraint would make the CI headless vet step fail on a package with no files; no build uses that tag for rela-deck.
status: wont-fix
---
