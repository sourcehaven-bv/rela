---
id: RR-0298LKD
type: review-response
title: Symlink inside a listed path not tested in the sandbox
finding: The claim that an inner symlink to .rela resolves to nothing inside the Linux sandbox had no test.
severity: significant
resolution: TestEngine_Run_CannotReadOutsideListedPaths reads a templates/pdf/link -> ../../.rela/secrets.yaml and requires the command to fail.
status: addressed
---
