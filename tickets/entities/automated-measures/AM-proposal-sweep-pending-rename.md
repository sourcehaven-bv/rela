---
id: AM-proposal-sweep-pending-rename
type: automated-measure
title: The proposal sweep keeps a rename whose hook has not run
description: A rename whose hook is pending keeps its proposals until the store's sweep wait; the concurrent sweep test uses the wait that production gives the store.
kind: test
location: internal/appbuild/proposalkeeper_test.go (TestProposalSweep_KeepsAPendingRename; TestProposalSweep_ConcurrentWrites)
status: active
---
