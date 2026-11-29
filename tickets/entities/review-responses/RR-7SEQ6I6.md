---
id: RR-7SEQ6I6
type: review-response
title: "Workflow path filters miss README and generator changes"
finding: "Only docs/** and site/** trigger a deploy."
severity: nit
reason: "README is not part of the site; generator changes regenerate docs/**, which triggers the deploy."
status: wont-fix
---
