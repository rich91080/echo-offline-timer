"""Fail closed before publishing a tag that differs from addon.json."""
import json
from pathlib import Path
import sys


def main(argv):
    if len(argv) != 1:
        return 2
    manifest = Path(__file__).resolve().parents[1] / "src" / "echoaddon" / "addon.json"
    try:
        version = json.loads(manifest.read_text(encoding="utf-8"))["version"]
    except (OSError, ValueError, KeyError, TypeError):
        return 2
    if not isinstance(version, str) or argv[0] != "v" + version:
        print("Release tag does not match add-on manifest version", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
