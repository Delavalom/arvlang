#!/bin/sh
# Render every card in cards.html to a 2x PNG with headless Chrome.
# Usage: sh brand/render.sh
#   out/<card>.png   every card (ignored by git, rebuilt here)
#   banner.png       the README banner, out/banner.png cut to 256 colours (committed)
# Needs Google Chrome, Pillow, and network access for the Archivo font.
set -e
cd "$(dirname "$0")"
mkdir -p out
CHROME=${CHROME:-"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"}
for spec in banner:1280x640 lines:900x260 leak:900x260 bugs:900x260 portrait:1080x1350; do
  id=${spec%%:*}; size=${spec#*:}; w=${size%x*}; h=${size#*x}
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
    --default-background-color=00000000 --virtual-time-budget=10000 \
    --window-size="$w,$h" --screenshot="out/$id.png" "file://$PWD/cards.html?card=$id" >/dev/null 2>&1 || true   # Chrome can exit non-zero on teardown after writing the file
  test -s "out/$id.png" || { echo "render failed: $id" >&2; exit 1; }
  echo "out/$id.png $(sips -g pixelWidth -g pixelHeight "out/$id.png" | awk '/pixel/{printf $2" "}')"
done
# The README banner, cut to a 256-colour PNG so it stays under 1 MB (GitHub's social preview limit). Needs Pillow.
python3 -I -c '
from PIL import Image
Image.open("out/banner.png").quantize(colors=256, method=Image.Quantize.FASTOCTREE, dither=Image.Dither.FLOYDSTEINBERG).save("banner.png", optimize=True)'
echo "banner.png $(wc -c < banner.png | tr -d " ") bytes (README)"
