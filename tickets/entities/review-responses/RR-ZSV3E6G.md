---
id: RR-ZSV3E6G
type: review-response
title: Configure and the pipeline interact
finding: Configure edits raw host files, validates schema bytes alone and hashes raw bytes for its version token.
severity: significant
resolution: 'Addressed in the design: Configure edits the host step only, validates the pipeline output and folds pipeline input digests into its version token.'
status: addressed
---
