---
id: AM-store-conformance-case-insensitive-disk
type: automated-measure
title: Store conformance suite runs on a case-insensitive disk
description: fsstore runs storetest.RunAll a second time on storagetest.CaseInsensitiveFS, a fake that copies the APFS case-folding rules. A write path that removes or misses a file under a case variant fails on any OS, including Linux CI.
kind: test
location: internal/store/fsstore (TestConformance_CaseInsensitiveDisk); internal/storage/storagetest (CaseInsensitiveFS)
status: proposed
---

Added by BUG-XU5O0WO. MemFS and Linux directories distinguish case, so the
existing suite could not see a case-only rename delete the file it had just
written on macOS.
