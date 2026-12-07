---
id: release-dmg-explicit-size
type: automated-measure
title: The release DMG step sizes its disk image explicitly
description: hdiutil create gets -size of the staging folder plus 20% and 20 MB instead of its own -srcfolder estimate, so a growing app bundle cannot outgrow the image.
kind: ci
location: .github/workflows/release.yml (Create DMG step)
status: active
---

## What this catches

A desktop bundle that grows past hdiutil's implicit size estimate. Without
`-size`, a staging folder of about 70 MB failed with "No space left on device"
(BUG-1YDTHIY). The explicit size scales with the bundle, and the free space
compresses away in the UDZO image.
