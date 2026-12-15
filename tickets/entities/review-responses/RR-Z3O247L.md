---
id: RR-Z3O247L
type: review-response
title: A cancelled run waits for its child processes
finding: '[security] The shell gets the signal, but a child that holds the pipes keeps the run and its job slot active.'
severity: significant
reason: This existed before the change. The limits on output do not make it worse, and they remove the hang on a long line. Stopping the whole process group changes how every command is cancelled, on each platform, so it needs its own fix and tests. BUG-80FBV00 tracks it.
status: deferred
---
