"""Regenerates the screenshots of the site (development only).

Usage, through make so that the locked environment is used:

    make docs-screenshots PAGE=<page>     # PAGE empty: every page

A screenshot script is site/screenshots/<page>/imageNN.py (docs/design/public-docs.md
section 6.8). It starts an example with `go run ./examples/<x>` on a free port,
opens /docs or /redoc with Playwright (viewport 960x1080, light theme) and writes
site/docs/en/img/<chapter>/<page>/imageNN.png. No script exists yet; the first
ones come with the pages that need an image.
"""

import runpy
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent


def main(argv: list[str]) -> int:
    page = argv[1] if len(argv) > 1 else ""
    pattern = f"{page}/image*.py" if page else "*/image*.py"
    scripts = sorted(HERE.glob(pattern))
    if not scripts:
        print(f"no screenshot scripts match site/screenshots/{pattern}", file=sys.stderr)
        return 0 if not page else 1
    for script in scripts:
        print(f"running {script.relative_to(HERE.parent)}")
        runpy.run_path(str(script), run_name="__main__")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
