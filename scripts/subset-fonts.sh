#!/bin/sh
# Rebuilds the fonts embedded in history PDFs (internal/pdf/fonts) from the
# unhinted Noto Sans TTFs of a notofonts release, keeping Latin, Greek,
# Cyrillic and common symbols. Needs fonttools (pip install fonttools).
#
#   scripts/subset-fonts.sh path/to/NotoSans/unhinted/ttf
set -eu
src=${1:?usage: $0 <dir with NotoSans-Regular.ttf and NotoSans-Bold.ttf>}
out=$(dirname "$0")/../internal/pdf/fonts
unicodes="U+0020-007E,U+00A0-024F,U+0370-03FF,U+0400-04FF,U+2000-206F,U+20A0-20CF,U+2100-214F,U+2190-21FF"
for w in Regular Bold; do
	pyftsubset "$src/NotoSans-$w.ttf" --unicodes="$unicodes" --no-hinting --desubroutinize \
		--layout-features='' --name-IDs='*' --notdef-outline --output-file="$out/NotoSans-$w.ttf"
done
ls -l "$out"/NotoSans-*.ttf
