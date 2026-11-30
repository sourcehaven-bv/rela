"""Generate changelog.md from GitHub release data during the mkdocs build.

The Pages workflow writes the releases API response to the file named by
RELA_RELEASES_JSON. Without it the page says no release data was available,
so a local build still passes --strict.
"""

import html
import json
import os
import re

from mkdocs.structure.files import File

REPO = "https://github.com/sourcehaven-bv/rela"
ENTRY = re.compile(r"^\* (?:[0-9a-f]{7,40}: )?(?P<text>.+?)(?: \((?:@[^)]+|[^()<]+ <[^>]+>)\))?$")
PR = re.compile(r"\(\\#(\d+)\)")
SKIP = re.compile(r"^deps(\(|:)")
TAG = re.compile(r"^v[0-9A-Za-z.-]+$")


def _entries(body):
    in_changelog = False
    for line in (body or "").splitlines():
        if line.startswith("## "):
            in_changelog = line.strip() == "## Changelog"
            continue
        m = ENTRY.match(line.strip()) if in_changelog else None
        if not m or SKIP.match(m.group("text")):
            continue
        text = html.escape(m.group("text"), quote=False)
        text = re.sub(r"([\\`*_\[\]{}#])", r"\\\1", text)
        yield PR.sub(lambda p: f"([#{p.group(1)}]({REPO}/pull/{p.group(1)}))", text)


def render(releases):
    out = [
        "# Changelog",
        "",
        f"Every release of rela, newest first. Downloads are on the [releases page]({REPO}/releases).",
        "",
    ]
    if releases is None:
        out.append("This build had no release data.")
        return "\n".join(out) + "\n"
    shown = [r for r in releases if not r.get("draft") and TAG.match(r.get("tag_name") or "")]
    shown.sort(key=lambda r: r.get("published_at") or "", reverse=True)
    for r in shown:
        tag = r["tag_name"]
        date = (r.get("published_at") or "")[:10]
        pre = " (pre-release)" if r.get("prerelease") else ""
        out += [f"## {tag}{pre}", "", f"Released {date}. [Release notes]({REPO}/releases/tag/{tag})", ""]
        items = list(_entries(r.get("body")))
        out += [f"- {e}" for e in items] or ["No user-facing changes listed."]
        out.append("")
    return "\n".join(out)


def _load():
    path = os.environ.get("RELA_RELEASES_JSON")
    if not path:
        return None
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
    if data and isinstance(data[0], list):
        data = [r for page in data for r in page]
    return data


def on_files(files, config):
    files.append(File.generated(config, "changelog.md", content=render(_load())))
    return files
