---
id: RR-A159S4U
type: review-response
title: 'Design: Source bytes not set by every loader'
finding: Six sites decode Config with yaml.Unmarshal; a Source field would be forgotten and the UI config silently empty.
severity: significant
resolution: Dropped Source. The UI keys are captured as opaque YAML sections by the normal decode, so every loader carries them.
status: addressed
---
