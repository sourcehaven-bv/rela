"""MkDocs hook that sets each page's "Edit this page" link.

Most of docs/ is generated, so the link points at the source file:

- Pages written by scripts/generate-docs.lua start with a comment that names
  the source entity in docs-project/entities/.
- Pages built by rela-docs (see the justfile) are listed in RELA_DOCS_SOURCES.
- Any other page in docs/ is hand-written and links to itself.

A generated page whose header names no source gets no link.
"""

import logging
import re

log = logging.getLogger("mkdocs.hooks.edit_links")

BRANCH = "develop"

GENERATED = re.compile(r"<!-- This file is auto-generated from ([^ ]+)\. Do not edit directly\. -->")

RELA_DOCS_SOURCES = {
    "tutorials/record-collection-tutorial.md": "tutorials/record-collection/manual.md",
    "tutorials/project-management-tutorial.md": "tutorials/project-management/manual.md",
    "examples/ticket-tracker-manual.md": "prototypes/data-entry/manual/tickets-manual.md",
}


def source_path(src_uri, markdown):
    first_line = markdown.lstrip().split("\n", 1)[0]
    if "auto-generated" in first_line:
        match = GENERATED.match(first_line)
        if match is None or not match.group(1).endswith(".md"):
            log.info("no edit link for %s: header names no source file", src_uri)
            return None
        return match.group(1)
    return RELA_DOCS_SOURCES.get(src_uri, "docs/" + src_uri)


def on_page_markdown(markdown, page, config, files):
    path = source_path(page.file.src_uri, markdown)
    repo = (config.get("repo_url") or "").rstrip("/")
    page.edit_url = f"{repo}/edit/{BRANCH}/{path}" if path and repo else None
    return markdown
