---
id: RR-K1TI3IR
type: review-response
title: State-rows test fails on memorybackend
finding: appbuild_states_warn_test.go seeds through a first build and reads the warning from a second. The memorybackend recipe gives every build a new empty store, so the rows are gone.
severity: significant
resolution: The file is tagged !memorybackend with the reason.
status: addressed
---
