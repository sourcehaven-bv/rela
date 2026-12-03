---
id: RR-S13JZMB
type: review-response
title: Filter keys are hard-wired to the list shape
finding: The filter-key exception in parseLivePath only applies to liveList. The _gantts case would be refused by checkLivePlural.
severity: significant
resolution: Gantt paths parse in their own case before the plural case and validate through liveGanttQuery which accepts liveFilterKey. Test rows cover filters on a gantt.
status: addressed
---
