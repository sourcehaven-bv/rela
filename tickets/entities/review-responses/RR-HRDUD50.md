---
id: RR-HRDUD50
type: review-response
title: Unvalidated ui blocks readable through the accessor
finding: '[security] UISection(name) returned any block including ones no validator checked.'
severity: minor
resolution: UISection returns the zero value unless name is the linked UI (pure uiSectionFor); uiconf and relaapp route through it. Tested.
status: addressed
---
