---
id: RR-T0W8G4T
type: review-response
title: Vendored mermaid version no longer checked
finding: check-vendored.sh was removed with the frontend lockfile.
severity: minor
resolution: site/package.json pins mermaid and site/hooks/mermaid.py copies it into the build. Dependabot updates it and osv-scanner checks the lockfile.
reason: 'Follow-up: give site/ its own package.json pin and dependabot entry.'
status: addressed
---
