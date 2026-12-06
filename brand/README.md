# Arv brand kit

Arv has no screen, so the number is the picture. These cards use the Labs style: near-black, one pastel tint per card for all type, numbers in white bold, one white pill, film grain, and liquid "lava" only at the edges.

| Card | Size | Tint | Lava | Use |
|---|---|---|---|---|
| `banner` | 1280×640 | lavender | ribbon | top of the README; also the GitHub social preview |
| `lines` | 900×260 | lavender | peek | social post: 28 lines against 115 |
| `leak` | 900×260 | salmon | glow | social post: the break-in test |
| `bugs` | 900×260 | lime | drops | social post: 431 planted bugs |
| `portrait` | 1080×1350 | lavender | marble | social post: the year in numbers |

Every number is listed with its source in [`NUMBERS.md`](NUMBERS.md).

## Files

- `cards.html`: all five cards. Open it in Chrome to see them; `?card=<id>` shows one.
- `labs.css`: the Labs style tokens and components (vendored).
- `lava.js`: the lava renderer (vendored). `LAVA.mount(el, pattern, { seed, avoid })` paints the background, lava and grain; `avoid` keeps lava out from behind text.
- `render.sh`: renders every card to a 2x PNG in `out/` (ignored by git) and writes `banner.png`, the only render the README shows.

## Rebuild

```sh
sh brand/render.sh
```

It needs Google Chrome, Python with Pillow, and network access for the Archivo font.
