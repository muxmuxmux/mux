#!/usr/bin/env python3
"""Generates BrandMarks.kt, the networks' real marks (apps.md "Network marks"), from Simple Icons SVG
files. The version is pinned in deliverable/deps.lock; download its icons into an empty folder first:

    V=16.38.1; D=$(mktemp -d)
    for s in whatsapp telegram messenger instagram googlemessages signal discord reddit x github gmail; do
      curl -sf -o "$D/$s.svg" "https://cdn.jsdelivr.net/npm/simple-icons@$V/icons/$s.svg"
    done
    curl -sf -o "$D/simple-icons.json" "https://cdn.jsdelivr.net/npm/simple-icons@$V/data/simple-icons.json"
    python3 -I deliverable/scripts/gen-brand-marks.py "$D" "$V"

simple-icons.json carries each brand's official colour ("hex"), which the colour network icons use
(views.md "Network branding"). Then run gen-network-icons.py for the notification icons. Brands missing from Simple Icons (removed at
their owners' request, or never added) keep the app's own glyph; never take them from elsewhere.
"""
import json
import os
import re
import sys
import xml.etree.ElementTree as ET

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "app/shared/src/commonMain/kotlin/io/most/shared/BrandMarks.kt")

# Simple Icons slug -> Kotlin name.
MARKS = {
    "whatsapp": "WhatsApp",
    "telegram": "Telegram",
    "messenger": "Messenger",
    "instagram": "Instagram",
    "googlemessages": "GoogleMessages",
    "signal": "Signal",
    "discord": "Discord",
    "reddit": "Reddit",
    "x": "X",
    "github": "GitHub",
    "gmail": "Gmail",
}
SVG = "{http://www.w3.org/2000/svg}"


ARGS = {"M": 2, "L": 2, "H": 1, "V": 1, "C": 6, "S": 4, "Q": 4, "T": 2, "A": 7, "Z": 0}
NUMBER = re.compile(r"[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?")


def normalize(d):
    """Rewrites SVG path data with every number and arc flag separated. Simple Icons writes arc flags
    run together ("a1 1 0 01.5.5"), which some Android path parsers misread."""
    out, i, cmd = [], 0, None
    while i < len(d):
        ch = d[i]
        if ch in " ,\t\n":
            i += 1
            continue
        if ch.upper() in ARGS:
            cmd = ch
            out.append(ch)
            i += 1
            if ch.upper() == "Z":
                cmd = None
            continue
        if cmd is None:
            sys.exit("path data has numbers without a command")
        n = ARGS[cmd.upper()]
        for k in range(n):
            while i < len(d) and d[i] in " ,\t\n":
                i += 1
            if cmd.upper() == "A" and k in (3, 4):
                if i >= len(d) or d[i] not in "01":
                    sys.exit("bad arc flag")
                out.append(d[i])
                i += 1
                continue
            m = NUMBER.match(d, i)
            if not m:
                sys.exit("bad number at %d" % i)
            out.append(m.group(0))
            i = m.end()
        # Further coordinates repeat the command (a moveto's become linetos).
        if cmd == "M":
            cmd = "L"
        elif cmd == "m":
            cmd = "l"
    return " ".join(out)


def read(folder, slug):
    path = os.path.join(folder, slug + ".svg")
    if not os.path.isfile(path):
        return None
    try:
        root = ET.parse(path).getroot()
    except ET.ParseError:
        return None  # a 404 page, not an icon
    paths = [p.get("d") for p in root.iter(SVG + "path")]
    title = next((t.text for t in root.iter(SVG + "title")), slug)
    if root.get("viewBox") != "0 0 24 24" or len(paths) != 1:
        sys.exit("%s: not a single-path 24x24 Simple Icons SVG" % slug)
    d = paths[0]
    if not re.fullmatch(r"[MmLlHhVvCcSsQqTtAaZz0-9.,\- e]+", d):
        sys.exit("%s: unexpected characters in the path" % slug)
    return title, normalize(d)


def colours(folder):
    """Each slug's official brand colour from Simple Icons' data file, as RRGGBB."""
    path = os.path.join(folder, "simple-icons.json")
    if not os.path.isfile(path):
        sys.exit("simple-icons.json is missing from the folder")
    with open(path) as f:
        data = json.load(f)
    icons = data if isinstance(data, list) else data.get("icons", [])
    out = {}
    for icon in icons:
        slug, hexval = icon.get("slug"), icon.get("hex", "")
        if slug in MARKS and re.fullmatch(r"[0-9A-Fa-f]{6}", hexval):
            out[slug] = hexval.upper()
    return out


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    folder, version = sys.argv[1], sys.argv[2]
    found = {}
    for slug, name in MARKS.items():
        got = read(folder, slug)
        if got:
            found[slug] = (name,) + got
    hexes = colours(folder)
    for slug in found:
        if slug not in hexes:
            sys.exit("%s: no colour in simple-icons.json" % slug)
    missing = sorted(set(MARKS) - set(found))
    lines = [
        "package io.most.shared",
        "",
        "import androidx.compose.ui.graphics.Color",
        "import androidx.compose.ui.graphics.SolidColor",
        "import androidx.compose.ui.graphics.vector.ImageVector",
        "import androidx.compose.ui.graphics.vector.addPathNodes",
        "import androidx.compose.ui.unit.dp",
        "",
        "// Generated by deliverable/scripts/gen-brand-marks.py from Simple Icons %s (simpleicons.org," % version,
        "// CC0 1.0). Do not edit by hand. The marks are trademarks of their owners and identify the",
        "// networks only (apps.md \"Network marks\", deliverable/NOTICE).",
        "",
        "private fun mark(name: String, pathData: String): ImageVector =",
        "    ImageVector.Builder(name = name, defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)",
        "        .addPath(pathData = addPathNodes(pathData), fill = SolidColor(Color.Black))",
        "        .build()",
        "",
        "/**",
        " * The real one-colour marks of the networks Simple Icons has, tinted by NetworkIcon, and each",
        " * brand's official colour (Simple Icons' \"hex\") for the colour network icons.",
        " */",
        "object BrandMarks {",
    ]
    for slug in MARKS:
        if slug not in found:
            continue
        name, title, d = found[slug]
        lines.append("    /** %s (Simple Icons \"%s\"). */" % (title, slug))
        lines.append('    val %s: ImageVector = mark("%s", "%s")' % (name, slug, d))
    lines.append("")
    lines.append("    /** Each mark's brand colour, by Simple Icons slug. */")
    lines.append("    val hex: Map<String, Color> = mapOf(")
    for slug in MARKS:
        if slug in found:
            lines.append('        "%s" to Color(0xFF%s),' % (slug, hexes[slug]))
    lines.append("    )")
    lines.append("}")
    with open(OUT, "w") as f:
        f.write("\n".join(lines) + "\n")
    print("wrote %d marks to %s" % (len(found), OUT))
    if missing:
        print("missing (keep the app's glyph): " + ", ".join(missing))


main()
