# Glyph catalog generation

`glyphs.json` contains **2,469 unique codepoints** as ordinary editable
`reference.glyph` records. Runtime loading uses the existing embedded JSON
pipeline; it performs no generation, network access, or font installation.

## Sources

- Official Unicode names come from Python's `unicodedata` **17.0.0** database,
  corresponding to [Unicode 17.0.0 UnicodeData.txt](https://www.unicode.org/Public/17.0.0/ucd/UnicodeData.txt).
- Icon names and private-use assignments come from
  [Nerd Fonts v3.4.0 glyphnames.json](https://github.com/ryanoasis/nerd-fonts/blob/v3.4.0/glyphnames.json).
  The generator requires SHA-256
  `e2d10d23f5bff0bd6f0676e9b01d9789fcdc656de7b498a2955c27716ea4439c`.
- Terminal cell widths come from the project's pinned
  `github.com/charmbracelet/x/ansi.StringWidth`, shared with rendering.
  A font or terminal can draw a particular glyph differently; this field
  describes the application's layout width, not installed-font coverage.

## Coverage

Every assigned printable codepoint in the requested Unicode blocks is
included: Box Drawing (128), Block Elements (32), Geometric Shapes (96),
Arrows (112), Supplemental Arrows A/B (144), Dingbats (192), Miscellaneous
Symbols (256), Miscellaneous Technical (256), Mathematical Operators (256),
and Braille Patterns (256). Another 95 punctuation/currency symbols supplement
those blocks without duplicating codepoints.

The 646 unique Nerd Font icons comprise every named Powerline/Powerline Extra
glyph (40), every Codicon (438), every distinct Seti codepoint (160), and the
eight icons preserved from the original library. Aliases remain searchable in
tags. Upstream's named Powerline assignments include gaps in U+E0A0–U+E0D4;
unassigned private-use positions are not presented as invented icons.

This catalog covers the terminal symbol blocks and icon families specified by
the feature brief. It is not the complete Unicode repertoire or every Nerd
Font family. No font outlines or font binaries are redistributed.

## Reproduction and checks

`defaults/reference/generate_glyphs.py` requires a Python installation with
Unicode 17.0.0 and the Go toolchain/dependencies pinned by `go.mod`. Run it
from the repository through the serial `~/bin/heavy` wrapper with
`GOWORK=off GOFLAGS=-trimpath`. It downloads and checksum-verifies the pinned
Nerd Fonts metadata, or accepts `--nerd-fonts PATH` for an offline copy.
`--check` regenerates in memory and fails if the committed catalog differs.
The generator invokes the generic `widths.go` helper through Go; the helper
maps JSON strings on stdin to terminal widths on stdout.

Catalog tests verify complete block coverage, source-name examples,
uniqueness, encoding metadata, terminal widths, retained icons, and curated
punctuation. `BenchmarkGlyphCatalogParse` measures the JSON-to-map decoder
workload used by config loading without a machine-dependent timing assertion.

## Attribution

Nerd Fonts metadata is redistributed under its source-files MIT license;
see [LICENSE-NERD-FONTS.txt](LICENSE-NERD-FONTS.txt) and the
[upstream licensing statement](https://github.com/ryanoasis/nerd-fonts/blob/v3.4.0/LICENSE).
Unicode data is maintained by the Unicode Consortium; see the
[Unicode data license](LICENSE-UNICODE.txt).
