---
id: RR-Z4WGBPS
type: review-response
title: Alias order after the move
finding: An alias used in quick_entry with its anchor in about could encode as invalid YAML.
severity: nit
resolution: Requires an anchor in about referenced from quick_entry; no in-tree or reported config does that and the load would fail loudly.
reason: Requires an anchor in about referenced from quick_entry; no in-tree or reported config does that and the load would fail loudly.
status: wont-fix
---
