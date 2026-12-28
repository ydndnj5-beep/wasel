#!/usr/bin/env python3
"""Wasel brand mark generator.

Concept: the Arabic letter «و» is the hero. Its loop carries a lime
"file packet" dot; its sweeping tail is the connection path that lands
on a phone, while dotted signal hops link the loop to a computer
monitor. Name (واصل = connected / it arrives) + service (phone <->
computer local transfer) in one mark. Bold strokes only, so it stays
readable at 48px and in monochrome.

Outputs (run from repo root):
  windows/icon.png (1024) + windows/icon.ico (multi-size)
  android/res/mipmap-*/ic_launcher.png (all densities)
  assets/wasel-logo.svg (master vector)
  brand sheet + deliverable icon when --deliverables is passed
"""
import math
import os
import sys

from PIL import Image, ImageDraw, ImageFilter, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SS = 4  # supersampling
INK = (7, 13, 26)
TEAL = (45, 212, 191)
CYAN = (56, 189, 248)
LIME = (163, 230, 53)
WHITE = (238, 243, 255)
DEEP = (8, 47, 63)
DEEP2 = (14, 116, 144)


def cubic(p0, p1, p2, p3, n=90):
    pts = []
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        x = u**3 * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t**3 * p3[0]
        y = u**3 * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t**3 * p3[1]
        pts.append((x, y))
    return pts


def stroke(d, pts, width, color):
    # Stamp circles along the path: PIL line joints leave scratch
    # artifacts on thick curves.
    r = width / 2
    step = max(1.0, r / 3)
    for (x0, y0), (x1, y1) in zip(pts, pts[1:]):
        dist = math.hypot(x1 - x0, y1 - y0)
        n = max(1, int(dist / step))
        for i in range(n + 1):
            x = x0 + (x1 - x0) * i / n
            y = y0 + (y1 - y0) * i / n
            d.ellipse([x - r, y - r, x + r, y + r], fill=color)


def gradient_bg(size):
    img = Image.new("RGB", (size, size))
    px = img.load()
    for y in range(size):
        for x in range(size):
            t = (x / size) * 0.55 + (1 - y / size) * 0.45
            px[x, y] = tuple(int(DEEP[i] + (DEEP2[i] - DEEP[i]) * t) for i in range(3))
    glow = Image.new("RGB", (size, size), (0, 0, 0))
    gd = ImageDraw.Draw(glow)
    gd.ellipse([size * .45, -size * .55, size * 1.45, size * .45], fill=(10, 70, 60))
    gd.ellipse([-size * .5, size * .55, size * .5, size * 1.55], fill=(8, 40, 80))
    from PIL import ImageChops
    return ImageChops.add(img, glow.filter(ImageFilter.GaussianBlur(size // 8)))


def draw_mark(size=1024, background=True, mono=None, rounded=True):
    """Draw the mark on a size x size canvas. mono: RGB tuple for 1-color."""
    S = size * SS
    k = S / 512.0

    def P(x, y):
        return (x * k, y * k)

    if background:
        img = gradient_bg(256).resize((S, S), Image.BILINEAR).convert("RGBA")
        if rounded:
            mask = Image.new("L", (S, S), 0)
            ImageDraw.Draw(mask).rounded_rectangle(
                [0, 0, S - 1, S - 1], int(512 * 0.225 * k), fill=255)
            img.putalpha(mask)
    else:
        img = Image.new("RGBA", (S, S), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    main = mono or WHITE
    accent = mono or LIME

    # Computer monitor (top-left)
    d.rounded_rectangle([*P(64, 92), *P(196, 188)], int(18 * k),
                        outline=main, width=int(22 * k))
    stroke(d, [P(130, 196), P(130, 224)], int(18 * k), main)
    stroke(d, [P(96, 228), P(164, 228)], int(18 * k), main)

    # Dotted signal hops: monitor -> و loop
    for cx, cy, r in [(226, 128, 11), (254, 142, 11)]:
        d.ellipse([*P(cx - r, cy - r), *P(cx + r, cy + r)], fill=accent)

    # The و loop (hero) with the lime file-packet dot inside
    cx, cy, r = 340, 178, 66
    d.ellipse([*P(cx - r, cy - r), *P(cx + r, cy + r)],
              outline=main, width=int(40 * k))
    d.ellipse([*P(cx - 18, cy - 18), *P(cx + 18, cy + 18)], fill=accent)

    # The و tail: connection path sweeping down to the phone
    tail = cubic(P(374, 224), P(404, 332), P(330, 408), P(234, 408))
    tail += cubic(P(234, 408), P(188, 408), P(160, 394), P(152, 372))[1:]
    stroke(d, tail, int(40 * k), main)

    # Phone (bottom-left), tail lands on it
    d.rounded_rectangle([*P(76, 322), *P(144, 436)], int(20 * k),
                        outline=main, width=int(22 * k))
    d.ellipse([*P(103, 402), *P(117, 416)], fill=accent)

    return img.resize((size, size), Image.LANCZOS)


SVG = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">
  <!-- Wasel mark: the letter و as a connection path between a computer
       monitor and a phone, lime dot = the file packet that arrives. -->
  <defs>
    <linearGradient id="bg" x1="0" y1="1" x2="1" y2="0">
      <stop offset="0" stop-color="#082f3f"/>
      <stop offset="1" stop-color="#0e7490"/>
    </linearGradient>
  </defs>
  <rect width="512" height="512" rx="115" fill="url(#bg)"/>
  <g fill="none" stroke="#eef3ff" stroke-linecap="round">
    <rect x="64" y="92" width="132" height="96" rx="18" stroke-width="22"/>
    <path d="M130 196v28M96 228h68" stroke-width="18"/>
    <circle cx="340" cy="178" r="66" stroke-width="44"/>
    <path d="M374 224c30 108-44 184-140 184-46 0-74-14-82-36" stroke-width="44"/>
    <rect x="76" y="322" width="68" height="114" rx="20" stroke-width="22"/>
  </g>
  <g fill="#a3e635">
    <circle cx="226" cy="128" r="11"/>
    <circle cx="254" cy="142" r="11"/>
    <circle cx="340" cy="178" r="20"/>
    <circle cx="110" cy="409" r="7"/>
  </g>
</svg>
"""


def brand_sheet(path):
    W, H = 1600, 1040
    img = Image.new("RGB", (W, H), INK)
    d = ImageDraw.Draw(img)
    F = "/usr/share/fonts/truetype/noto/NotoSansArabic-%s.ttf"

    def txt(xy, s, size, color=WHITE, weight="Regular", anchor="ra"):
        d.text(xy, s, font=ImageFont.truetype(F % weight, size), fill=color,
               anchor=anchor, direction="rtl", language="ar")

    logo = draw_mark(560)
    img.paste(logo, (90, 90), logo)
    txt((W - 90, 120), "واصل.", 92, WHITE, "Bold")
    txt((W - 90, 245), "العلامة: حرف «و» هو الطريق", 40, TEAL, "Bold")
    lines = [
        "حلقة الواو تحمل نقطة الملف الليمونية: الملف وصل.",
        "ذيل الواو منحنى اتصال ينزل لحد الموبايل،",
        "ونقط إشارة بتربط الحلقة بشاشة الكمبيوتر.",
        "الاسم والخدمة في علامة واحدة: موبايل وكمبيوتر",
        "متصلين محليًا، من غير ما يسحب من الباقة.",
    ]
    y = 330
    for ln in lines:
        txt((W - 90, y), ln, 33, (157, 176, 208))
        y += 56

    # small sizes row
    txt((W - 90, 660), "بأحجام صغيرة:", 30, TEAL, "Bold")
    x = W - 90
    for s in (96, 64, 48, 32):
        im = draw_mark(s)
        img.paste(im, (x - s, 720), im)
        x -= s + 46
    # light + dark + mono
    txt((90, 660), "على فاتح، غامق، لون واحد:", 30, TEAL, "Bold", anchor="la")
    d.rounded_rectangle([90, 720, 270, 900], 24, fill=(240, 244, 248))
    im = draw_mark(150)
    img.paste(im, (105, 735), im)
    mono = draw_mark(150, background=False, mono=WHITE)
    img.paste(mono, (300, 735), mono)
    mono_b = draw_mark(150, background=False, mono=(10, 20, 30))
    d.rounded_rectangle([480, 720, 660, 900], 24, fill=(240, 244, 248))
    img.paste(mono_b, (495, 735), mono_b)
    txt((W - 90, H - 60), "واصل: نقل ملفات محلي مشفّر بين الموبايل والكمبيوتر",
        28, (120, 140, 175))
    img.save(path)
    print("brand sheet:", path)


def main():
    master = draw_mark(1024)
    master.save(os.path.join(ROOT, "windows", "icon.png"))
    master.save(os.path.join(ROOT, "windows", "icon.ico"),
                sizes=[(16, 16), (24, 24), (32, 32), (48, 48),
                       (64, 64), (128, 128), (256, 256)])
    os.makedirs(os.path.join(ROOT, "assets"), exist_ok=True)
    with open(os.path.join(ROOT, "assets", "wasel-logo.svg"), "w") as f:
        f.write(SVG)
    for density, s in [("mdpi", 48), ("hdpi", 72), ("xhdpi", 96),
                       ("xxhdpi", 144), ("xxxhdpi", 192)]:
        folder = os.path.join(ROOT, "android", "res", "mipmap-" + density)
        os.makedirs(folder, exist_ok=True)
        draw_mark(s).save(os.path.join(folder, "ic_launcher.png"))
    print("icons written")
    if "--deliverables" in sys.argv:
        out = os.path.expanduser("~/workspace/your_files/wasel")
        master.save(os.path.join(out, "icon.png"))
        brand_sheet(os.path.join(out, "wasel-logo.png"))


if __name__ == "__main__":
    main()
