---
paths:
  - "tools/commentbody/**"
---

# Code comments (TKT-GL18KOA)

- **No comment inside a function body, Go or TypeScript.** When a line needs
  explaining, rename the function or variable, extract a helper, or name the
  constant. Closures count as body. Directives are always fine (`//go:`,
  `//nolint:`, `//plimsoll:`, `eslint-`, `@ts-`, coverage markers). A Go
  group that starts with `#nosec`, `nosemgrep`, `nolint` or `coverage-ignore`
  is allowed whole, so its justification lines may follow it.
- **A function doc is at most 10 prose lines.** Directive lines and blank
  lines do not count. Split the function or trim the doc to its contract.
- **Escape hatch: `why: <reason>`.** For a fact no name can carry, such as a
  library-bug workaround. The reason text is required.
- **Existing findings sit in a baseline that may only shrink:**
  `tools/commentbody/baseline.json` (`just comment-body`). Counts are per
  file. A higher count fails. A lower one only prints a note, so a cleanup
  cannot break an unrelated PR; run `just comment-body-update` to lock the
  gain in. Do not raise a count to make a build pass.
- CI also runs `go run ./tools/commentbody -against origin/<base>` on PRs. It
  fails when a baseline gains a file or a higher count than the base.
- rela-deck runs the same checker (`go tool commentbody`) and keeps the
  TypeScript half (`frontend/comment-body-baseline.json`).
- Out of scope: test files and Go generated files. A `why:` comment is one
  group (adjacent `//` lines); the first line must start with `why:` and give
  a reason.
