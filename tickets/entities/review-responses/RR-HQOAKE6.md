---
id: RR-HQOAKE6
type: review-response
title: "Manual Pages run deploys from any branch"
finding: "workflow_dispatch on a feature branch could replace the live site."
severity: minor
resolution: "Upload and deploy also require github.ref == refs/heads/develop."
status: addressed
---
