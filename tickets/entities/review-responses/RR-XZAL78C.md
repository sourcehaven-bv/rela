---
id: RR-XZAL78C
type: review-response
title: 'Design: new App methods would break the plimsoll cap'
finding: SetEditorBundle and Assets would push App past max-methods/max-exported-methods.
severity: critical
resolution: No App methods added. WithUI takes a factory func(UIHost) UI; NewRouter builds UIHost from a.assets and a.Cfg; UI.EditorBundle supplies the editor bytes.
status: addressed
---
