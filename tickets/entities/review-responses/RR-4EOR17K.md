---
id: RR-4EOR17K
type: review-response
title: customFS helper skipped the nested custom/ root
finding: '[security] The test helper opened one os.Root on the project and read custom/<name>. rela opens custom/ as a root of its own. The two symlink tests used absolute targets, which os.Root refuses anyway, so they passed without pinning the nested root.'
severity: significant
resolution: The helper opens custom/ as its own root and both tests use relative targets (../schema.yaml and ../metamodel.yaml). Against a single-root helper both tests now fail.
status: addressed
---
