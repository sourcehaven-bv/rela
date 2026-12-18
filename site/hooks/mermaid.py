"""Adds mermaid from site/node_modules to the built site as assets/js/mermaid.min.js.

The version is pinned in site/package.json, so Dependabot updates it and
osv-scanner checks it. The theme's rela.js loads the file.
"""

from pathlib import Path

from mkdocs.exceptions import PluginError
from mkdocs.structure.files import File

SOURCE = Path(__file__).resolve().parent.parent / "node_modules/mermaid/dist/mermaid.min.js"


def on_files(files, config):
    if not SOURCE.is_file():
        raise PluginError(f"{SOURCE} not found: run `npm ci --ignore-scripts --prefix site`")
    files.append(File.generated(config, "assets/js/mermaid.min.js", abs_src_path=str(SOURCE)))
    return files
