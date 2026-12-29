#!/usr/bin/env python3
"""Build a standalone skill archive from an explicit list of distributable files."""

from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parents[1]
NAME = "lanmiao-image"
SKILL = ROOT / "skills" / NAME
OUTPUT = ROOT / "release" / f"{NAME}-V2.zip"


def main():
    files = {
        "SKILL.md": SKILL / "SKILL.md",
        "agents/openai.yaml": SKILL / "agents/openai.yaml",
        "scripts/image.py": SKILL / "scripts/image.py",
        "INSTALL.md": ROOT / "docs/IMAGE_SKILL.md",
        "LICENSE": ROOT / "LICENSE",
        "NOTICE": ROOT / "NOTICE",
    }
    OUTPUT.parent.mkdir(exist_ok=True)
    with ZipFile(OUTPUT, "w") as archive:
        for path, source in files.items():
            entry = ZipInfo(f"{NAME}/{path}")
            entry.external_attr = (0o100755 if path.endswith(".py") else 0o100644) << 16
            archive.writestr(entry, source.read_bytes(), compress_type=ZIP_DEFLATED)
    print(OUTPUT)


if __name__ == "__main__":
    main()
