#!/usr/bin/env python3
"""Rebuild glyphs.json with Python Unicode 17.0.0 and pinned Nerd Fonts data.

Run from the repository root through ~/bin/heavy with GOWORK=off and
GOFLAGS=-trimpath. --nerd-fonts accepts the upstream file for offline builds.
No font binaries are downloaded or embedded. See generator/README.md.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import unicodedata
import urllib.request


UNICODE_VERSION = "17.0.0"
NERD_VERSION = "3.4.0"
NERD_URL = f"https://raw.githubusercontent.com/ryanoasis/nerd-fonts/v{NERD_VERSION}/glyphnames.json"
NERD_SHA256 = "e2d10d23f5bff0bd6f0676e9b01d9789fcdc656de7b498a2955c27716ea4439c"
ROOT = Path(__file__).resolve().parents[2]
BLOCKS = [
    ("Box Drawing", 0x2500, 0x257F, ["border", "box", "line"]),
    ("Block Elements", 0x2580, 0x259F, ["block", "bar", "progress"]),
    ("Geometric Shapes", 0x25A0, 0x25FF, ["shape", "badge", "indicator"]),
    ("Arrows", 0x2190, 0x21FF, ["arrow", "direction", "navigation"]),
    ("Supplemental Arrows", 0x27F0, 0x27FF, ["arrow", "direction"]),
    ("Supplemental Arrows", 0x2900, 0x297F, ["arrow", "direction"]),
    ("Dingbats & Checkmarks", 0x2700, 0x27BF, ["dingbat", "checkmark", "decoration"]),
    ("Miscellaneous Symbols", 0x2600, 0x26FF, ["symbol", "status", "weather"]),
    ("Miscellaneous Technical", 0x2300, 0x23FF, ["technical", "keyboard", "media"]),
    ("Mathematical Operators", 0x2200, 0x22FF, ["math", "operator"]),
    ("Braille Patterns", 0x2800, 0x28FF, ["braille", "spinner", "sparkline", "plot"]),
]
PUNCTUATION = "•‣◦·…—–§¶†‡©®™°±×÷€£¥¢₿№‥※‼⁇⁈⁉‰‱′″‴‹›«»‐‑‒―‖‗‘’‚‛“”„‟⁂⁃⁎⁑⁕⁖⁘⁙⁚⁛⁜⁝⁞₠₡₢₣₤₥₦₧₨₩₪₫₭₮₯₰₱₲₳₴₵₶₷₸₹₺₻₼₽₾"
FAMILIES = {
    "pl": ("Powerline", ["powerline", "separator", "terminal", "prompt"]),
    "ple": ("Powerline", ["powerline", "separator", "terminal", "prompt"]),
    "cod": ("Nerd Font UI & Development", ["codicons", "ui", "development"]),
    "seti": ("Nerd Font Files & Languages", ["seti", "file", "language"]),
}
# Preserve the original library's Nerd Font glyphs, using upstream names.
EXTRA_ICONS = {
    "fa-folder", "fa-folder_open", "md-file", "md-file_document",
    "dev-git_branch", "md-source_commit", "dev-git_merge", "md-git",
}
# Search aliases preserve the starter library's familiar vocabulary.
ALIASES = {
    0x2713: ["success", "done"], 0x2717: ["error", "failure"],
    0x26A0: ["alert", "caution"], 0x23F3: ["waiting", "time"],
    0x2190: ["back"], 0x2192: ["forward"], 0x2191: ["north"],
    0x2193: ["south"], 0x21B3: ["return", "branch"],
    0x21C4: ["swap", "exchange"], 0x2605: ["favorite", "bookmark"],
    0x2610: ["empty", "unchecked"], 0x2611: ["checked", "done"],
    0x2612: ["excluded", "crossed"], 0x229F: ["mixed", "indeterminate"],
    0x25B6: ["play", "expand"], 0x25BE: ["expand", "dropdown"],
    0x25C9: ["focused", "radio"], 0x25CB: ["idle", "indicator"],
    0x25CF: ["dot"], 0x2026: ["more", "overflow"],
    0xF07B: ["directory", "font", "awesome"],
    0xF07C: ["directory", "font", "awesome"],
    0xF0214: ["document", "material", "design"],
    0xF0219: ["document", "material", "design"],
    0xE725: ["version", "control", "devicons"],
    0xF0718: ["version", "control", "material", "design"],
    0xE727: ["version", "control", "devicons"],
    0xF02A2: ["version", "control", "material", "design"],
}


def record(codepoint, title, category, tags):
    glyph = chr(codepoint)
    words = re.findall(r"[a-z0-9]+", title.lower())
    return {
        "id": f"{codepoint:04x}", "title": title, "glyph": glyph,
        "codepoint": f"U+{codepoint:04X}", "category": category,
        "tags": sorted(set(tags + words + ALIASES.get(codepoint, []))),
        "text": glyph,
        "goEscape": f"\\u{codepoint:04x}" if codepoint <= 0xFFFF else f"\\U{codepoint:08x}",
        "htmlEntity": f"&#x{codepoint:04X};",
        "utf8Hex": glyph.encode("utf-8").hex(" "),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--nerd-fonts", type=Path, help="local pinned glyphnames.json")
    parser.add_argument("--check", action="store_true", help="verify without writing")
    args = parser.parse_args()
    if unicodedata.unidata_version != UNICODE_VERSION:
        raise SystemExit(f"requires Unicode {UNICODE_VERSION}; Python has {unicodedata.unidata_version}")
    source = args.nerd_fonts.read_bytes() if args.nerd_fonts else urllib.request.urlopen(NERD_URL, timeout=30).read()
    if hashlib.sha256(source).hexdigest() != NERD_SHA256:
        raise SystemExit("Nerd Fonts source checksum mismatch")
    names = json.loads(source)
    records = {}
    for category, start, end, tags in BLOCKS:
        for cp in range(start, end + 1):
            name = unicodedata.name(chr(cp), "")
            if name and chr(cp).isprintable():
                records[cp] = record(cp, name, category, ["unicode"] + tags)
    for glyph in PUNCTUATION:
        cp = ord(glyph)
        if cp not in records:
            records[cp] = record(cp, unicodedata.name(glyph), "Punctuation, Bullets & Currency", ["unicode", "punctuation", "currency"])
    for name, item in sorted(names.items()):
        family = name.split("-", 1)[0]
        if family not in FAMILIES and name not in EXTRA_ICONS:
            continue
        category, tags = FAMILIES.get(family, ("Nerd Font Files & Git", ["file", "git", family]))
        cp = int(item["code"], 16)
        if cp in records:
            records[cp]["tags"] = sorted(set(records[cp]["tags"] + [name] + name.replace("-", "_").split("_")))
        else:
            records[cp] = record(cp, name, category, ["nerd-font", name] + tags)
    rows = sorted(records.values(), key=lambda row: (row["category"], int(row["id"], 16)))
    widths = subprocess.run(
        ["go", "run", "./defaults/reference/generator"], cwd=ROOT,
        input=json.dumps([row["glyph"] for row in rows]), text=True,
        capture_output=True, check=True,
        env={**os.environ, "GOWORK": "off", "GOFLAGS": os.environ.get("GOFLAGS", "-trimpath")},
    )
    for row, width in zip(rows, json.loads(widths.stdout), strict=True):
        row["cellWidth"] = width
    output = "[\n" + ",\n".join("  " + json.dumps(row, ensure_ascii=False) for row in rows) + "\n]\n"
    path = ROOT / "defaults/reference/glyphs.json"
    if args.check:
        if path.read_text() != output:
            raise SystemExit("glyphs.json is stale; regenerate it")
    else:
        path.write_text(output)
    print(f"{len(rows)} unique glyphs; Unicode {UNICODE_VERSION}, Nerd Fonts {NERD_VERSION}; {len(output.encode())} bytes")


if __name__ == "__main__":
    main()
