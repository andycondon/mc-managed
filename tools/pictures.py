"""Draws the README's pictures into docs/images, each in a light and a dark version.

Run it from anywhere: python3 tools/pictures.py. It needs only Python. The light
pictures are set by day and the dark ones by night. It fails, and writes nothing,
when text has less than 4.5 to 1 contrast with what is behind it: list a new pair
of colours in PAIRS.

The README shows the hero as wide as the page and the others 720 wide. Text in
those is 23 or larger, so that it can be read on a phone, at half that size.
"""
import sys
from pathlib import Path

IMAGES = Path(__file__).resolve().parent.parent / "docs" / "images"
SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Inter, Helvetica, Arial, sans-serif"
MONO = "ui-monospace, SFMono-Regular, Menlo, Consolas, 'DejaVu Sans Mono', monospace"

DAY = dict(
    night=False, sky0="#dff1fb", sky1="#fdf1df", edge="#c9dbe4", ink="#1b2a3a", soft="#43566a",
    go="#0b6b61", back="#a83a10", card="#ffffff", card_edge="#b9ccd6", pill="#ffffff",
    grass="#86c98a", grass2="#5dab76", hill="#a9dba4", rock="#b39c86", rock2="#8c7560",
    wall="#fff6e6", wall2="#ead9bd", roof="#d9673f", window="#7fb7d6", trunk="#8a6547",
    leaf="#3f9468", leaf2="#58ab7c", new="#e8a33a", glass="#5d9db8", wood="#7a5638", wood_ink="#fff3df",
    light="#ffd36b", store="#cfe9e4", store_ink="#0b4f48")
NIGHT = dict(
    night=True, sky0="#0f1734", sky1="#33265a", edge="#453a75", ink="#f5f2ff", soft="#c9c3e6",
    go="#79e3cd", back="#ffc277", card="#1c2148", card_edge="#5a559a", pill="#141937",
    grass="#3f8f78", grass2="#2d6d61", hill="#2f6f68", rock="#5d5484", rock2="#40396a",
    wall="#d9cfe9", wall2="#a99cc9", roof="#b5523f", window="#ffd36b", trunk="#5b4660",
    leaf="#2b7566", leaf2="#38897a", new="#e8a33a", glass="#b9dcff", wood="#6b4a35", wood_ink="#fff3df",
    light="#fff0c2", store="#1f5b58", store_ink="#e2fff8")

# Text, what is behind it.
PAIRS = [(t, b) for t in ("ink", "soft", "go", "back") for b in ("sky0", "sky1", "card", "pill")]
PAIRS += [("wood_ink", "wood"), ("store_ink", "store")]


def text(x, y, s, size, fill, weight=400, anchor="start", mono=False):
    family = f' font-family="{MONO}"' if mono else ""
    return f'<text x="{x:g}" y="{y:g}" font-size="{size}" font-weight="{weight}" fill="{fill}" text-anchor="{anchor}"{family}>{s}</text>\n'


def frame(t, w, h, title, desc, body, stars_from=0):
    """The whole picture: the sky, with body in front of it. Stars are
    drawn right of stars_from only, since behind small text they look like specks."""
    stars = ""
    if t["night"]:
        for i in range(w * h // 9000):
            x, y = (i * 197 + 61) % (w - 40) + 20, (i * 131 + 37) % (h - 40) + 20
            if x >= stars_from:
                stars += f'<circle cx="{x}" cy="{y}" r="{1 + i % 3 * .4:g}"/>'
        stars = f'<g fill="#fff" fill-opacity=".38">{stars}</g>\n'
    return f'''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" width="{w}" height="{h}" font-family="{SANS}" role="img" aria-labelledby="t d">
<title id="t">{title}</title>
<desc id="d">{desc}</desc>
<defs>
<linearGradient id="sky" x1="0" y1="0" x2=".5" y2="1"><stop offset="0" stop-color="{t['sky0']}"/><stop offset="1" stop-color="{t['sky1']}"/></linearGradient>
<linearGradient id="rock" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{t['rock']}"/><stop offset="1" stop-color="{t['rock2']}"/></linearGradient>
<linearGradient id="grass" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="{t['grass']}"/><stop offset="1" stop-color="{t['grass2']}"/></linearGradient>
<linearGradient id="beam" x1="1" y1="0" x2="0" y2="0"><stop offset="0" stop-color="{t['light']}" stop-opacity=".6"/><stop offset="1" stop-color="{t['light']}" stop-opacity="0"/></linearGradient>
<marker id="go" viewBox="0 0 10 10" refX="6" refY="5" markerWidth="4" markerHeight="4" orient="auto"><path d="M0 0L10 5L0 10z" fill="{t['go']}"/></marker>
<marker id="back" viewBox="0 0 10 10" refX="6" refY="5" markerWidth="4" markerHeight="4" orient="auto"><path d="M0 0L10 5L0 10z" fill="{t['back']}"/></marker>
</defs>
<rect x="1" y="1" width="{w - 2}" height="{h - 2}" rx="22" fill="url(#sky)" stroke="{t['edge']}" stroke-width="2"/>
{stars}{body}</svg>
'''


def orb(t, x, y, r):
    """The sun by day, a crescent moon by night."""
    if t["night"]:
        return f'<path d="M{x} {y - r}A{r} {r} 0 1 0 {x + r} {y + r * .2:g}A{r * .82:g} {r * .82:g} 0 0 1 {x} {y - r}Z" fill="{t["light"]}"/>\n'
    return f'<circle cx="{x}" cy="{y}" r="{r * 1.6:g}" fill="{t["light"]}" fill-opacity=".25"/><circle cx="{x}" cy="{y}" r="{r}" fill="{t["light"]}"/>\n'


def tree(t, x, y, s=1.0):
    return (f'<g transform="translate({x} {y}) scale({s})"><rect x="-3" y="-16" width="6" height="18" rx="2" fill="{t["trunk"]}"/>'
            f'<circle cx="0" cy="-30" r="17" fill="{t["leaf"]}"/><circle cx="-6" cy="-36" r="9" fill="{t["leaf2"]}"/></g>\n')


def house(t, x, y, w, h, roof, windows=2):
    o = f'<rect x="{x}" y="{y - h}" width="{w}" height="{h}" fill="{t["wall"]}"/><rect x="{x + w * .72:g}" y="{y - h}" width="{w * .28:g}" height="{h}" fill="{t["wall2"]}"/>'
    o += f'<path d="M{x - 7} {y - h + 1}L{x + w / 2:g} {y - h - w * .5:g}L{x + w + 7} {y - h + 1}Z" fill="{roof}" stroke="{roof}" stroke-width="4" stroke-linejoin="round"/>'
    step = w / windows
    for i in range(windows):
        o += f'<rect x="{x + step * (i + .5) - 6:g}" y="{y - h + 11}" width="12" height="14" rx="2" fill="{t["window"]}"/>'
    return o + "\n"


def lighthouse(t, x, y):
    o = ""
    if t["night"]:
        o += f'<path d="M{x} {y - 122}L{x - 105} {y - 150}V{y - 94}Z" fill="url(#beam)"/>'
    o += f'<path d="M{x - 15} {y}L{x - 10} {y - 110}H{x + 10}L{x + 15} {y}Z" fill="{t["wall"]}"/>'
    o += f'<path d="M{x - 13.8:g} {y - 26}L{x - 12.7:g} {y - 50}H{x + 12.7:g}L{x + 13.8:g} {y - 26}Z M{x - 11.6:g} {y - 74}L{x - 10.6:g} {y - 97}H{x + 10.6:g}L{x + 11.6:g} {y - 74}Z" fill="{t["roof"]}"/>'
    o += f'<rect x="{x - 14}" y="{y - 114}" width="28" height="5" rx="2" fill="{t["trunk"]}"/><rect x="{x - 8}" y="{y - 131}" width="16" height="17" fill="{t["light"]}"/>'
    return o + f'<path d="M{x - 12} {y - 130}L{x} {y - 146}L{x + 12} {y - 130}Z" fill="{t["roof"]}"/>\n'


def island(t, x, y, s, built=False):
    """A world on a floating island, whose ground is at (x, y). built adds a windmill."""
    o = f'<g transform="translate({x} {y}) scale({s})">\n'
    o += '<path d="M-140 4C-128 40 -92 46 -76 74C-62 98 -30 92 -8 122C10 96 44 104 62 72C80 48 126 42 140 4Z" fill="url(#rock)"/>'
    o += '<ellipse cx="0" cy="2" rx="142" ry="25" fill="url(#grass)"/>\n'
    o += f'<path d="M-112 -6C-84 -56 -44 -52 -14 -8Z" fill="{t["hill"]}"/><path d="M-30 -8C4 -44 52 -40 84 -8Z" fill="{t["hill"]}" fill-opacity=".75"/>\n'
    o += lighthouse(t, -78, 2) + tree(t, -112, 6, .8) + house(t, -46, 10, 58, 36, t["roof"]) + tree(t, 28, 12, .95)
    if built:
        o += f'<path d="M66 8L73 -50H97L104 8Z" fill="{t["wall"]}"/><path d="M69 -48L85 -68L101 -48Z" fill="{t["new"]}"/><rect x="79" y="-14" width="12" height="22" rx="5" fill="{t["trunk"]}"/>'
        for turn in (20, 110, 200, 290):
            o += f'<g transform="translate(85 -46) rotate({turn})"><rect x="-2" y="-48" width="4" height="48" fill="{t["trunk"]}"/><rect x="1" y="-47" width="13" height="34" rx="2" fill="{t["new"]}"/></g>'
        o += f'<circle cx="85" cy="-46" r="4.5" fill="{t["trunk"]}"/>\n'
    else:
        o += tree(t, 106, 6, .7)
    return o + "</g>\n"


def dome(t, x, y, s, label, size=23):
    """The glass over an island at the same place, on a wooden foot with a label."""
    o = f'<g transform="translate({x} {y}) scale({s})">'
    o += f'<path d="M-166 134V-40A166 166 0 0 1 166 -40V134Z" fill="{t["glass"]}" fill-opacity=".10" stroke="{t["glass"]}" stroke-width="3.5"/>'
    o += '<path d="M-143 -52A146 146 0 0 1 -66 -168" fill="none" stroke="#fff" stroke-opacity=".75" stroke-width="7" stroke-linecap="round"/>'
    o += f'<circle cx="0" cy="-215" r="9" fill="{t["wood"]}"/>'
    o += f'<rect x="-186" y="132" width="372" height="46" rx="12" fill="{t["wood"]}"/></g>\n'
    return o + text(x, y + 155 * s + size * .36, label, size, t["wood_ink"], 600, "middle")


def pill(t, x, y, w, s, colour):
    """A command to type, centred on (x, y)."""
    return (f'<rect x="{x - w / 2:g}" y="{y - 25}" width="{w}" height="50" rx="25" fill="{t["pill"]}" stroke="{colour}" stroke-width="3"/>'
            + text(x, y + 8, s, 24, colour, 700, "middle", True))


def hero(t):
    w, h = 1080, 430
    o = orb(t, 1022, 62, 22)
    o += text(56, 122, "mc-managed", 76, t["ink"], 800)
    o += text(59, 192, "Upgrade the server.", 40, t["go"], 600)
    o += text(59, 242, "Keep the world.", 40, t["back"], 700)
    o += text(59, 320, "A backup every night and before", 33, t["soft"])
    o += text(59, 362, "each upgrade. One command to undo.", 33, t["soft"])
    o += island(t, 852, 232, .92) + dome(t, 852, 232, .92, "Last backup: Dec 21", 30)
    return frame(t, w, h, "mc-managed. Upgrade the server. Keep the world.",
                 "A small island with a house, a lighthouse and trees stands under a glass dome. A label on its foot says: Last backup, December 21.", o, stars_from=640)


def undo(t):
    w, h = 720, 640
    lx, rx, y = 186, 540, 330
    o = f'<path d="M186 118C186 40 540 40 540 158" fill="none" stroke="{t["go"]}" stroke-width="6" marker-end="url(#go)"/>\n'
    o += pill(t, 362, 58, 354, "mcsctl release 26.4.1", t["go"])
    o += text(362, 114, "backs up the world,", 23, t["ink"], 500, "middle") + text(362, 143, "then upgrades", 23, t["ink"], 500, "middle")
    o += island(t, lx, y, .82) + dome(t, lx, y, .82, "backup, kept safe")
    o += island(t, rx, y, .98, True)
    o += text(627, 226, "built since", 23, t["back"], 600, "middle")
    o += text(lx, 512, "Minecraft 1.21.11", 25, t["ink"], 700, "middle") + text(rx, 512, "Minecraft 26.4.1", 25, t["ink"], 700, "middle")
    o += f'<path d="M540 528C540 592 480 584 450 584H250C216 584 186 580 186 534" fill="none" stroke="{t["back"]}" stroke-width="6" marker-end="url(#back)"/>\n'
    o += pill(t, 362, 584, 214, "mcsctl undo", t["back"])
    return frame(t, w, h, "Upgrade, and go back",
                 "mcsctl release 26.4.1 backs up the world on Minecraft 1.21.11 and then upgrades it. On the new version, a windmill is built. mcsctl undo goes back to the old version and the backup, which has no windmill.", o)


def card(t, x, y, w, h, title, lines, mono=False):
    o = f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="16" fill="{t["card"]}" stroke="{t["card_edge"]}" stroke-width="2"/>'
    o += text(x + w / 2, y + 40, title, 26, t["go"] if mono else t["ink"], 700, "middle", mono)
    for i, line in enumerate(lines):
        o += text(x + w / 2, y + 74 + i * 30, line, 23, t["soft"], 400, "middle")
    return o + "\n"


def parts(t):
    w, h = 720, 830
    def arrow(d, colour="go", dash=""):
        return f'<path d="{d}" fill="none" stroke="{t[colour]}" stroke-width="5" {dash} marker-end="url(#{colour})"/>\n'
    o = text(180, 52, "Your Mac", 28, t["ink"], 800, "middle") + text(540, 52, "Each Mac that plays", 28, t["ink"], 800, "middle")
    o += card(t, 28, 72, 304, 126, "mcsctl", ["upgrades, undoes,", "and shows how it is"], True)
    o += card(t, 388, 72, 304, 126, "mcplay", ["starts your game with", "the right mods"], True)
    o += arrow("M180 200V250") + card(t, 28, 262, 304, 92, "your private repo", ["what the server runs"])
    o += arrow("M180 356V426")
    o += arrow("M540 200V426")
    o += text(558, 270, "asks for", 23, t["ink"]) + text(558, 299, "its versions,", 23, t["ink"]) + text(558, 328, "then joins", 23, t["ink"])
    o += f'<rect x="28" y="438" width="664" height="216" rx="20" fill="{t["card"]}" fill-opacity=".45" stroke="{t["go"]}" stroke-width="3"/>'
    o += text(360, 480, "The server", 28, t["ink"], 800, "middle")
    o += card(t, 48, 502, 296, 130, "mcs-guard", ["backs up the world,", "checks it, restores it"], True)
    o += card(t, 376, 502, 296, 130, "the game", ["Minecraft, Fabric", "and your mods"])
    o += arrow("M180 634V704", "back")
    o += text(204, 688, "mcsctl copies the backups", 23, t["ink"])
    o += f'<rect x="28" y="716" width="664" height="86" rx="16" fill="{t["store"]}"/>'
    o += text(360, 751, "A second copy, somewhere else", 26, t["store_ink"], 700, "middle") + text(360, 783, "such as a folder in iCloud Drive", 23, t["store_ink"], 400, "middle")
    return frame(t, w, h, "What runs where",
                 "On your Mac, mcsctl writes what the server runs in your private repo, and the server follows it. On each Mac that plays, mcplay asks the game for its versions and joins. On the server, mcs-guard backs up the world beside the game. mcsctl copies the backups somewhere else.", o, stars_from=w)


def luminance(colour):
    parts = [int(colour[i:i + 2], 16) / 255 for i in (1, 3, 5)]
    parts = [p / 12.92 if p <= .03928 else ((p + .055) / 1.055) ** 2.4 for p in parts]
    return .2126 * parts[0] + .7152 * parts[1] + .0722 * parts[2]


def contrast(a, b):
    low, high = sorted((luminance(a), luminance(b)))
    return (high + .05) / (low + .05)


def main():
    themes = {"light": DAY, "dark": NIGHT}
    faint = [f"{name}: {a} on {b} is {contrast(t[a], t[b]):.2f} to 1"
             for name, t in themes.items() for a, b in PAIRS if contrast(t[a], t[b]) < 4.5]
    if faint:
        sys.exit("Too little contrast:\n" + "\n".join(faint))
    IMAGES.mkdir(parents=True, exist_ok=True)
    for name, t in themes.items():
        for draw in (hero, undo, parts):
            (IMAGES / f"{draw.__name__}-{name}.svg").write_text(draw(t), encoding="utf-8")


if __name__ == "__main__":
    main()
