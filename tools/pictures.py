"""Draws the README's pictures into docs/images, each in a light and a dark version.

Run it from anywhere: python3 tools/pictures.py. It needs only Python. The light
pictures are set by day and the dark ones by night. It fails, and writes nothing,
when text has less than 4.5 to 1 contrast with what is behind it: list a new pair
of colours in PAIRS.

The README shows the hero as wide as the page and the others 720 wide. Text in
those is 23 or larger, so that it can be read on a phone, at half that size.

The world is built of cubes, each face a grid of 4 by 4 pixels. world lays the
cubes, and pixels says what is on a face. The textures are this script's own:
don't copy the game's.
"""
import sys
from pathlib import Path

IMAGES = Path(__file__).resolve().parent.parent / "docs" / "images"
SANS = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Inter, Helvetica, Arial, sans-serif"
MONO = "ui-monospace, SFMono-Regular, Menlo, Consolas, 'DejaVu Sans Mono', monospace"

DAY = dict(
    night=False, sky0="#dff1fb", sky1="#fdf1df", edge="#c9dbe4", ink="#1b2a3a", soft="#43566a",
    go="#0b6b61", back="#a83a10", card="#ffffff", card_edge="#b9ccd6", pill="#ffffff",
    grass="#7cc06a", dirt="#a5754f", stone="#9a9a98", plank="#c99a62", brick="#f4ead8", red="#cf5a3c", window="#8fcbe8",
    trunk="#7d5a3a", leaf="#4c9a4a", new="#e8a33a", glass="#5d9db8", wood="#7a5638", wood_ink="#fff3df",
    light="#ffd36b", store="#cfe9e4", store_ink="#0b4f48")
NIGHT = dict(
    night=True, sky0="#0f1734", sky1="#33265a", edge="#453a75", ink="#f5f2ff", soft="#c9c3e6",
    go="#79e3cd", back="#ffc277", card="#1c2148", card_edge="#5a559a", pill="#141937",
    grass="#3f8a6c", dirt="#6b5078", stone="#5f5a88", plank="#94749a", brick="#cfc6e6", red="#b04f4a", window="#ffd36b",
    trunk="#5a4468", leaf="#2f7a64", new="#e8a33a", glass="#b9dcff", wood="#6b4a35", wood_ink="#fff3df",
    light="#fff0c2", store="#1f5b58", store_ink="#e2fff8")

# How light or dark the streaks in the wood are.
WOOD = (.88, .95, 1, 1, 1.06, 1.12)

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
<linearGradient id="beam" x1="1" y1="0" x2="0" y2="0"><stop offset="0" stop-color="{t['light']}" stop-opacity=".6"/><stop offset="1" stop-color="{t['light']}" stop-opacity="0"/></linearGradient>
<marker id="go" viewBox="0 0 10 10" refX="6" refY="5" markerWidth="4" markerHeight="4" orient="auto"><path d="M0 0L10 5L0 10z" fill="{t['go']}"/></marker>
<marker id="back" viewBox="0 0 10 10" refX="6" refY="5" markerWidth="4" markerHeight="4" orient="auto"><path d="M0 0L10 5L0 10z" fill="{t['back']}"/></marker>
</defs>
<rect x="1" y="1" width="{w - 2}" height="{h - 2}" rx="22" fill="url(#sky)" stroke="{t['edge']}" stroke-width="2"/>
{stars}{body}</svg>
'''


def orb(t, x, y, r):
    """The sun by day, a crescent moon by night, in pixels."""
    if not t["night"]:
        return (f'<path d="M{x - r * 1.6:g} {y - r * 1.6:g}h{r * 3.2:g}v{r * 3.2:g}h{-r * 3.2:g}z" fill="{t["light"]}" fill-opacity=".25"/>'
                f'<path d="M{x - r} {y - r}h{2 * r}v{2 * r}h{-2 * r}z" fill="{t["light"]}"/>\n')
    p, rows = r / 4, [(3, 7), (2, 5), (1, 4), (1, 4), (1, 4), (1, 4), (2, 5), (3, 7)]
    return f'<path d="{"".join(f"M{x - r + a * p:g} {y - r + i * p:g}h{(b - a) * p:g}v{p + .3:g}h{-(b - a) * p:g}z" for i, (a, b) in enumerate(rows))}" fill="{t["light"]}"/>\n'


def world(built):
    """The cubes of the island, as {(x, y, z): what it is made of}. x runs to the
    lower right, y to the lower left and z up; the ground's top is at z = 0."""
    cubes = {}

    def fill(xs, ys, zs, what):
        cubes.update({(x, y, z): what for x in xs for y in ys for z in zs})

    # The ground, and under it layers that get smaller.
    for depth, size in enumerate((6.9, 6.7, 6.1, 5.2, 4.2, 3.1, 1.9, .9)):
        for x in range(-6, 7):
            for y in range(-6, 7):
                if (abs(x) ** 2.6 + abs(y) ** 2.6) ** (1 / 2.6) + noise(x, y, depth) % 5 * .15 <= size:
                    cubes[x, y, -1 - depth] = "grass" if depth == 0 else "dirt" if depth == 1 else "stone"
    fill(range(-5, -1), range(-5, -2), [0], "grass")
    fill(range(-4, -2), range(-5, -3), [1], "grass")

    def tree(x, y, tall=2):
        fill(range(x - 1, x + 2), range(y - 1, y + 2), [tall, tall + 1], "leaf")
        fill([x], [y], range(tall), "trunk")
        fill([x], [y], [tall + 2], "leaf")

    # The lighthouse.
    for z in range(6):
        fill([-4, -3], [1, 2], [z], "red" if z in (1, 4) else "brick")
    fill([-4, -3], [1, 2], [6], "light")
    fill([-4, -3], [1, 2], [7], "red")
    # The house, with steps for a roof.
    fill(range(-1, 3), range(1, 4), range(3), "plank")
    cubes[0, 3, 0] = cubes[0, 3, 1] = "trunk"
    cubes[2, 3, 1] = cubes[2, 2, 1] = "window"
    fill(range(-1, 3), range(1, 4), [3], "red")
    fill(range(-1, 3), [2], [4], "red")
    tree(-3, 5, 1)
    tree(-1, -4)
    if built:
        # The windmill. Its sails stand clear of the tower, on the side to the lower left.
        fill(range(2, 5), range(-4, -1), range(7), "brick")
        fill(range(2, 5), range(-4, -1), [7], "red")
        fill([3], [-3], [8], "red")
        cubes[3, -2, 1] = "window"
        cubes[3, -1, 6] = "trunk"
        for i in (1, 2, 3):
            for x, z in ((3 + i, 6), (3 - i, 6), (3, 6 + i), (3, 6 - i)):
                cubes[x, -1, z] = "new"
    else:
        tree(4, -3, 1)
    return cubes


def noise(*at):
    """The same number each time for the same place, so that a picture never changes by itself."""
    n = 7
    for a in at:
        n = (n ^ a + 64) * 2654435761 % 2 ** 32
        n = (n ^ n >> 15) * 2246822519 % 2 ** 32
        n ^= n >> 13
    return n


def shade(colour, by):
    return "#" + "".join(f"{min(255, round(int(colour[i:i + 2], 16) * by)):02x}" for i in (1, 3, 5))


def pixels(t, what, face, at):
    """The 16 colours of a cube's face, row by row. face is 0 for the top, 1 for the left, 2 for the right."""
    light = (1.08, .92, .74)[face]
    rows = []
    for v in range(4):
        for u in range(4):
            n = noise(*at, face, u, v)
            made, by = what, (.93, 1, 1, 1.06)[n % 4]
            if what == "grass" and face and v > n // 7 % 2:
                made = "dirt"
            elif what in ("plank", "new") and face:
                by = .86 if v == 3 else (.98, 1.03)[n % 2]
            elif what == "brick":
                by = .9 if v % 2 and (u + v // 2 * 2) % 4 == 0 else (1, 1.02)[n % 2]
            elif what == "leaf":
                by = (.8, .95, 1.05, 1.18)[n % 4]
            elif what == "stone":
                by = (.86, 1, 1, 1.08)[n % 4]
            elif what == "trunk" and face:
                by = (.85, 1.05)[u % 2]
            elif what == "window" and face:
                made = "plank" if u in (0, 3) or v in (0, 3) else "window"
                by = 1.1 if u + v == 3 else 1
            elif what == "window":
                made = "plank"
            glows = made == "light" or made == "window" and t["night"]
            rows.append(shade(t[made], 1 if glows else round(light * by, 2)))
    return rows


def island(t, x, y, s, built=False):
    """A world of cubes on a floating island, the middle of whose ground is at (x, y). built adds a windmill."""
    cubes = world(built)
    o = f'<g transform="translate({x} {y}) scale({s * .8:g})" stroke-width=".7">\n'
    if t["night"]:
        o += '<path d="M-88 -160L-250 -205V-105L-88 -130Z" fill="url(#beam)"/>\n'
    # Each face: the cube that would hide it, its corner, and the steps to the next pixel along and down.
    faces = (((0, 0, 1), (0, -8), (4, 2), (-4, 2)), ((0, 1, 0), (-16, 0), (4, 2), (0, 5)), ((1, 0, 0), (0, 8), (4, -2), (0, 5)))
    for cx, cy, cz in sorted(cubes, key=lambda c: (sum(c), c)):
        px, py = (cx - cy) * 16, (cx + cy) * 8 - (cz + 1) * 20
        for face, ((nx, ny, nz), (ox, oy), (ax, ay), (dx, dy)) in enumerate(faces):
            if (cx + nx, cy + ny, cz + nz) in cubes:
                continue
            grid = pixels(t, cubes[cx, cy, cz], face, (cx, cy, cz))
            base = max(sorted(set(grid)), key=grid.count)
            drawn = {base: f"M{px + ox} {py + oy}l{4 * ax} {4 * ay}l{4 * dx} {4 * dy}l{-4 * ax} {-4 * ay}z"}
            for i, colour in enumerate(grid):
                if colour != base:
                    u, v = i % 4, i // 4
                    drawn[colour] = drawn.get(colour, "") + f"M{px + ox + u * ax + v * dx} {py + oy + u * ay + v * dy}l{ax} {ay}l{dx} {dy}l{-ax} {-ay}z"
            for colour, d in drawn.items():
                o += f'<path d="{d}" fill="{colour}"' + (f' stroke="{colour}"' if colour == base else "") + "/>"
    return o + "\n</g>\n"


def foot(t):
    """The wood under the glass: two planks, one on the other, in pixels of 6 with their grain running along them."""
    cols, rows = 62, 8
    o = '<g shape-rendering="crispEdges">'
    for v in range(rows):
        first = 1 if v in (0, rows - 1) else 0 # the corners are cut by a pixel
        u = first
        while u < cols - first:
            run = min(3 + noise(u, v, 5) % 8, cols - first - u)
            by = .74 if v == 3 else .84 if v == rows - 1 else WOOD[noise(u, v, 9) % len(WOOD)]
            o += f'<rect x="{-186 + u * 6}" y="{132 + v * 5.75:g}" width="{run * 6}" height="6" fill="{shade(t["wood"], by)}"/>'
            u += run
        for joint in ((19, 47) if v < 3 else (9, 35) if 3 < v else ()): # where one board ends and the next starts
            o += f'<rect x="{-186 + joint * 6}" y="{132 + v * 5.75:g}" width="6" height="6" fill="{shade(t["wood"], .74)}"/>'
    return o + "</g>"


def dome(t, x, y, s, label="", size=23):
    """The glass over an island at the same place, on a wooden foot that can have a label."""
    o = f'<g transform="translate({x} {y}) scale({s})">'
    o += f'<path d="M-166 134V-40A166 166 0 0 1 166 -40V134Z" fill="{t["glass"]}" fill-opacity=".10" stroke="{t["glass"]}" stroke-width="3.5"/>'
    o += '<path d="M-143 -52A146 146 0 0 1 -66 -168" fill="none" stroke="#fff" stroke-opacity=".75" stroke-width="7" stroke-linecap="round"/>'
    o += f'<circle cx="0" cy="-215" r="9" fill="{t["wood"]}"/>'
    o += foot(t) + "</g>\n"
    if label:
        o += text(x, y + 155 * s + size * .36, label, size, t["wood_ink"], 600, "middle")
    return o


def pill(t, x, y, w, s, colour):
    """A command to type, centred on (x, y)."""
    return (f'<rect x="{x - w / 2:g}" y="{y - 25}" width="{w}" height="50" rx="25" fill="{t["pill"]}" stroke="{colour}" stroke-width="3"/>'
            + text(x, y + 8, s, 24, colour, 700, "middle", True))


def hero(t):
    w, h = 1080, 430
    o = orb(t, 1022, 62, 22)
    o += text(56, 122, "mc-managed", 76, t["ink"], 800)
    for i, line in enumerate(["Smooth, easy upgrades", "and automatic backups for a", "modded Minecraft server"]):
        o += text(59, 206 + i * 54, line, 41, t["go"], 600)
    o += island(t, 852, 232, .92) + dome(t, 852, 232, .92)
    return frame(t, w, h, "mc-managed: smooth, easy upgrades and automatic backups for a modded Minecraft server",
                 "A small island with a house, a lighthouse and trees stands under a glass dome.", o, stars_from=640)


def undo(t):
    w, h = 720, 640
    lx, rx, y = 186, 540, 330
    o = f'<path d="M186 118C186 40 540 40 540 158" fill="none" stroke="{t["go"]}" stroke-width="6" marker-end="url(#go)"/>\n'
    o += pill(t, 362, 58, 354, "mcsctl release 26.4.1", t["go"])
    o += text(362, 114, "backs up the world,", 23, t["ink"], 500, "middle") + text(362, 143, "then upgrades", 23, t["ink"], 500, "middle")
    o += island(t, lx, y, .82) + dome(t, lx, y, .82, "backup, kept safe")
    o += island(t, rx, y, .98, True)
    o += text(632, 160, "built since", 23, t["back"], 600, "middle")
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
    o = text(180, 52, "The owner's Mac", 28, t["ink"], 800, "middle") + text(540, 52, "Each Mac that plays", 28, t["ink"], 800, "middle")
    o += card(t, 28, 72, 304, 126, "mcsctl", ["upgrades, undoes,", "and shows how it is"], True)
    o += card(t, 388, 72, 304, 126, "mcplay", ["starts the game with", "the right mods"], True)
    o += arrow("M180 200V250") + card(t, 28, 262, 304, 92, "a private repo", ["what the server runs"])
    o += arrow("M180 356V426")
    o += arrow("M540 200V426")
    o += text(558, 270, "asks for", 23, t["ink"]) + text(558, 299, "its versions,", 23, t["ink"]) + text(558, 328, "then joins", 23, t["ink"])
    o += f'<rect x="28" y="438" width="664" height="216" rx="20" fill="{t["card"]}" fill-opacity=".45" stroke="{t["go"]}" stroke-width="3"/>'
    o += text(360, 480, "The server", 28, t["ink"], 800, "middle")
    o += card(t, 48, 502, 296, 130, "mcs-guard", ["backs up the world,", "checks it, restores it"], True)
    o += card(t, 376, 502, 296, 130, "the game", ["Minecraft, Fabric", "and its mods"])
    o += arrow("M180 634V704", "back")
    o += text(204, 688, "mcsctl copies the backups", 23, t["ink"])
    o += f'<rect x="28" y="716" width="664" height="86" rx="16" fill="{t["store"]}"/>'
    o += text(360, 751, "A second copy, somewhere else", 26, t["store_ink"], 700, "middle") + text(360, 783, "such as a folder in iCloud Drive", 23, t["store_ink"], 400, "middle")
    return frame(t, w, h, "What runs where",
                 "On the owner's Mac, mcsctl writes what the server runs in a private repo, and the server follows it. On each Mac that plays, mcplay asks the game for its versions and joins. On the server, mcs-guard backs up the world beside the game. mcsctl copies the backups somewhere else.", o, stars_from=w)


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
    faint += [f"{name}: wood_ink on the lightest wood" for name, t in themes.items()
              if contrast(t["wood_ink"], shade(t["wood"], max(WOOD))) < 4.5]
    if faint:
        sys.exit("Too little contrast:\n" + "\n".join(faint))
    IMAGES.mkdir(parents=True, exist_ok=True)
    for name, t in themes.items():
        for draw in (hero, undo, parts):
            (IMAGES / f"{draw.__name__}-{name}.svg").write_text(draw(t), encoding="utf-8")


if __name__ == "__main__":
    main()
