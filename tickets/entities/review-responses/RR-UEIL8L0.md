---
id: RR-UEIL8L0
type: review-response
title: Face field shape differs across surfaces
finding: CLI JSON emits Face from an untagged struct while MCP would add face. Keep one shape and say the face is the row the rule judged.
severity: nit
resolution: CLI JSON keeps Face; MCP adds face; CLI text prints ID@face; guide documents both.
status: addressed
---
