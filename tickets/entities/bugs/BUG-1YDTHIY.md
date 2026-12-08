---
id: BUG-1YDTHIY
type: bug
title: 'Release DMG for darwin-amd64 fails: hdiutil runs out of space'
description: hdiutil create -srcfolder undersizes the darwin-amd64 DMG, so the Desktop (darwin-amd64) release job fails and v26.12.0 and v26.12.1 ship without an Intel DMG.
priority: high
effort: xs
why1: hdiutil create -srcfolder made a disk image too small for the 69 MB darwin-amd64 binary, so copying it into the mounted volume failed with No space left on device.
why2: Without -size, hdiutil estimates the image size from the source folder with too little slack. A staging folder of about 64 MB (arm64) fits; about 70 MB (amd64) does not. The reviewer reproduced the same threshold on macOS 27 with incompressible data, so the folder size matters, not the runner image.
why3: The DMG step relied on hdiutil's implicit sizing and had no headroom. The amd64 binary grew past the margin with the v26.12 releases.
why4: The release workflow only runs on a tag push, so the DMG step had no pre-merge feedback; the failure appeared first on v26.12.0.
why5: Release-only workflow steps are never exercised before a tag, and steps that depend on tool defaults (here hdiutil's size estimate) fail silently as inputs grow. A pre-merge dry run of the desktop packaging steps would have caught it on the PR that grew the binary.
prevention: Pass an explicit -size of the staging folder plus 20% and 20 MB, so the image scales with the bundle. A scratch workflow on the macOS runner (run 47916697419) reproduced the failure and confirmed the fix for both architectures.
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Summary

The `Desktop (darwin-amd64)` job of `release.yml` fails at "Create DMG" with
`hdiutil: create failed - No space left on device`. It failed on v26.12.0 and on
v26.12.1 (run 47874650932, also on rerun). The `npm pack`, `npm publish` and
`Update Homebrew Cask` jobs were also skipped, but not because of this failure.
npm is gated on the `NPM_PUBLISH` repository variable, which is not set.
Homebrew is disabled with `if: false`.

## Evidence

Both macOS matrix entries run on `macos-latest` (image `macos-26-arm64`); the
amd64 binary is cross-compiled. The arm64 job passes with the same command. The
amd64 binary is about 6 MB larger (69 MB vs 63 MB). `hdiutil create -srcfolder`
sizes the image from the source folder itself, and on the runner that estimate
leaves too little room for the larger binary.
