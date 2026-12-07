---
id: RR-5WRXIEJ
type: review-response
title: Fake palette rule differs from rela and Save had no rejection test
finding: 'The fake accepted only #rrggbb while rela accepts #rgb and #rrggbbaa. No rela test checked that paletteService.Save refuses an invalid palette with ErrInvalidPalette and stores nothing.'
severity: minor
resolution: The fake accepts the three hex forms rela accepts. New TestPaletteService_SaveRejectsInvalid in internal/httpapi pins the refusal and that nothing is stored or published; it fails when the check is removed.
status: addressed
---
