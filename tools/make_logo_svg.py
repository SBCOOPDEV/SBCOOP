"""
Builds the SBCOOP text logo as a vector SVG (text turned into paths).

Usage: python3 make_logo_svg.py <font .woff or .ttf> <output.svg>
Suggested font: Exo 2 Black Italic (SIL OFL 1.1, npm package @fontsource/exo-2,
file exo-2-latin-900-italic.woff). The SVG made no longer needs the font.
"""
import sys
from fontTools.ttLib import TTFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.pens.boundsPen import BoundsPen

TRACKING = -0.02  # as a fraction of an em (letters slightly tight, like the original design)
STROKE = 0.045    # dark outline, as a fraction of an em


def glyph_paths(font, text, x0, tracking_units):
    gs = font.getGlyphSet()
    cmap = font.getBestCmap()
    upm = font["head"].unitsPerEm
    paths, x = [], x0
    for ch in text:
        name = cmap[ord(ch)]
        pen = SVGPathPen(gs)
        # y points down in SVG: flip the vertical axis
        gs[name].draw(TransformPen(pen, (1, 0, 0, -1, x, 0)))
        paths.append(pen.getCommands())
        x += gs[name].width + tracking_units
    return paths, x, upm


def bounds(font, text, tracking_units):
    gs = font.getGlyphSet()
    cmap = font.getBestCmap()
    bp, x = BoundsPen(gs), 0
    for ch in text:
        name = cmap[ord(ch)]
        gs[name].draw(TransformPen(bp, (1, 0, 0, -1, x, 0)))
        x += gs[name].width + tracking_units
    return bp.bounds


def main():
    font = TTFont(sys.argv[1])
    out = sys.argv[2]
    upm = font["head"].unitsPerEm
    tr = TRACKING * upm
    sb, x_end, _ = glyph_paths(font, "SB", 0, tr)
    coop, _, _ = glyph_paths(font, "COOP", x_end + 0.01 * upm, tr)
    xmin, ymin, xmax, ymax = bounds(font, "SBCOOP", tr)
    pad = STROKE * upm
    vx, vy = xmin - pad, ymin - pad
    vw, vh = (xmax - xmin) + 2 * pad + 0.01 * upm, (ymax - ymin) + 2 * pad
    sw = STROKE * upm * 2  # half of the stroke is hidden under the fill
    svg = f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="{vx:.0f} {vy:.0f} {vw:.0f} {vh:.0f}" role="img" aria-label="SB COOP">
  <defs>
    <linearGradient id="sbFill" x1="0" y1="{ymin:.0f}" x2="0" y2="{ymax:.0f}" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#ffffff"/>
      <stop offset="0.55" stop-color="#e6dbff"/>
      <stop offset="1" stop-color="#b9a0ff"/>
    </linearGradient>
    <linearGradient id="coopFill" x1="0" y1="{ymin:.0f}" x2="0" y2="{ymax:.0f}" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#ff5a78"/>
      <stop offset="0.6" stop-color="#ff2350"/>
      <stop offset="1" stop-color="#d40f3c"/>
    </linearGradient>
  </defs>
  <g stroke="#1a0a30" stroke-width="{sw:.0f}" stroke-linejoin="round" paint-order="stroke">
    <g fill="url(#sbFill)">{''.join(f'<path d="{d}"/>' for d in sb)}</g>
    <g fill="url(#coopFill)">{''.join(f'<path d="{d}"/>' for d in coop)}</g>
  </g>
</svg>
'''
    with open(out, "w", encoding="utf-8") as f:
        f.write(svg)
    print(f"{out}: {len(svg)} bytes, viewBox {vw:.0f} x {vh:.0f}")


if __name__ == "__main__":
    main()
