---
id: RR-2RBFHI1
type: review-response
title: Tarball not bound to the job that built it
finding: Other jobs in the run execute install scripts and could upload an artifact that the publish job would take by name.
severity: significant
resolution: npm-pack exposes the tarball sha256 as a job output; npm-publish downloads by exact name into an empty directory and refuses a mismatch.
status: addressed
---
