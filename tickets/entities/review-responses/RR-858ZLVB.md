---
id: RR-858ZLVB
type: review-response
title: Repository and path discovery
finding: The project may live in a subdirectory (tickets/) or a git worktree whose .git is a file. Plan must open the repo with DetectDotGit and EnableDotGitCommonDir and map schema.yaml to a repo-relative path.
severity: significant
resolution: TreeFS runs the git binary (go-git refuses repos with extensions.worktreeConfig) with cmd.Dir set to the project directory and rev-parse --show-toplevel, and maps absolute paths under the toplevel to tree paths; paths outside it fail with not-exist.
status: addressed
---
