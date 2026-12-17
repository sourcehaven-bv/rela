---
id: RR-2JNA437
type: review-response
title: show_changeset can leak stored rows and reviewer edits
finding: A row op is stored as the whole list, and a reviewer's edit replaces the proposed value.
severity: significant
resolution: show_changeset shows no values and no reviewer names.
status: addressed
---
