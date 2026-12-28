#!/usr/bin/env python3
"""Faithful UI mockups of Wasel 1.3.1 (phone + Windows) using the app's real
colors, texts and layout from android Ui.java/MainActivity.java and windows/ui.go."""
import random
from PIL import Image, ImageDraw, ImageFont

INK = (7, 13, 26); PANEL = (13, 22, 40); PANEL2 = (17, 30, 54)
LINE = (30, 44, 71); TEXT = (238, 243, 255); MUTED = (147, 164, 196)
TEAL = (45, 212, 191); CYAN = (56, 189, 248); LIME = (163, 230, 53)
DARK = (4, 34, 43)
F = "/usr/share/fonts/truetype/noto/NotoSansArabic-%s.ttf"

def font(size, weight="Regular"):
    return ImageFont.truetype(F % weight, size)

def bg(w, h):
    img = Image.new("RGB", (w, h), INK)
    px = img.load()
    for y in range(h):
        for x in range(0, w, 4):
            t = (x / w) * 0.5 + (1 - y / h) * 0.5
            c = (int(7 + 10 * t), int(13 + 22 * t), int(26 + 34 * t))
            for dx in range(4):
                if x + dx < w:
                    px[x + dx, y] = c
    # lively glow orbs (soft teal/cyan/lime halos, like the real UI)
    glow = Image.new("RGB", (w, h), (0, 0, 0))
    gd = ImageDraw.Draw(glow)
    for cx, cy, r, col in [(int(w*.85), int(h*.05), int(w*.45), (10,60,55)),
                           (int(w*.05), int(h*.95), int(w*.4), (18,32,80)),
                           (int(w*.55), int(h*.45), int(w*.3), (8,45,40))]:
        gd.ellipse([cx-r, cy-r, cx+r, cy+r], fill=col)
    from PIL import ImageFilter, ImageChops
    img = ImageChops.add(img, glow.filter(ImageFilter.GaussianBlur(120)))
    return img

def rr(d, box, r, fill=None, outline=None, width=1):
    d.rounded_rectangle(box, r, fill=fill, outline=outline, width=width)

def grad_rr(img, box, r, c1=TEAL, c2=CYAN):
    x0, y0, x1, y1 = box
    g = Image.new("RGB", (x1 - x0, y1 - y0))
    gp = g.load()
    for x in range(g.width):
        t = x / max(1, g.width - 1)
        c = tuple(int(c1[i] + (c2[i] - c1[i]) * t) for i in range(3))
        for y in range(g.height):
            gp[x, y] = c
    mask = Image.new("L", g.size, 0)
    ImageDraw.Draw(mask).rounded_rectangle([0, 0, g.width - 1, g.height - 1], r, fill=255)
    img.paste(g, (x0, y0), mask)

def txt(d, xy, s, size, color=TEXT, weight="Regular", anchor="ra"):
    d.text(xy, s, font=font(size, weight), fill=color, anchor=anchor,
           direction="rtl", language="ar")

def center(d, cx, cy, s, size, color=TEXT, weight="Regular"):
    d.text((cx, cy), s, font=font(size, weight), fill=color, anchor="mm",
           direction="rtl", language="ar")

def logo(img, d, x, y, s):
    grad_rr(img, (x, y, x + s, y + s), int(s * 0.3))
    center(d, x + s // 2, y + s // 2 - 2, "و", int(s * 0.55), DARK, "Bold")

def qr(d, x, y, s, seed=7):
    rr(d, (x - 18, y - 18, x + s + 18, y + s + 18), 28, fill=(255, 255, 255))
    n = 25; m = s / n; rnd = random.Random(seed)
    for i in range(n):
        for j in range(n):
            if rnd.random() < 0.44:
                d.rectangle([x + i * m, y + j * m, x + (i + 1) * m, y + (j + 1) * m], fill=(10, 15, 25))
    for fx, fy in [(0, 0), (n - 7, 0), (0, n - 7)]:
        d.rectangle([x + fx * m, y + fy * m, x + (fx + 7) * m, y + (fy + 7) * m], fill=(255, 255, 255))
        d.rectangle([x + fx * m, y + fy * m, x + (fx + 7) * m, y + (fy + 7) * m], outline=(10, 15, 25), width=int(m))
        d.rectangle([x + (fx + 2) * m, y + (fy + 2) * m, x + (fx + 5) * m, y + (fy + 5) * m], fill=(10, 15, 25))

def phone():
    W, H = 900, 1750
    img = bg(W, H); d = ImageDraw.Draw(img)
    # header (RTL: logo right)
    logo(img, d, W - 150, 70, 92)
    txt(d, (W - 175, 62), "واصل.", 64, TEXT, "Bold")
    txt(d, (W - 175, 140), "ملفاتك توصل للكمبيوتر من غير ما تسحب من الباقة", 27, MUTED)
    # status card
    rr(d, (50, 230, W - 50, 480), 34, fill=PANEL, outline=LINE, width=2)
    d.ellipse([W - 115, 272, W - 85, 302], fill=LIME)
    txt(d, (W - 135, 258), "متصل بجهاز الكمبيوتر", 40, TEXT, "Bold")
    txt(d, (W - 90, 325), "اتصال مشفّر، واتأكدنا من بصمة الكمبيوتر.", 29, MUTED)
    rr(d, (W - 520, 392, W - 90, 452), 30, fill=PANEL2, outline=LIME, width=2)
    center(d, W - 305, 422, "متصل الآن، اتصال مشفّر", 27, LIME, "Bold")
    # scan button
    rr(d, (50, 510, W - 50, 600), 28, fill=PANEL2, outline=LINE, width=2)
    center(d, W // 2, 555, "امسح رمز الاتصال من الكمبيوتر", 34, TEXT, "SemiBold")
    # files card
    rr(d, (50, 600, W - 50, 1060), 34, fill=PANEL, outline=LINE, width=2)
    txt(d, (W - 90, 632), "ملفاتك", 38, TEXT, "Bold")
    txt(d, (W - 90, 688), "صور وفيديوهات ومستندات، اختر اللي عايز تبعته.", 27, MUTED)
    files = [("صورة العيلة", "جاهز للإرسال"),
             ("فيديو الرحلة", "جاهز للإرسال"),
             ("عقد الشغل", "جاهز للإرسال")]
    y = 745
    for name, sub in files:
        rr(d, (85, y, W - 85, y + 88), 22, fill=(10, 19, 34), outline=LINE, width=1)
        txt(d, (W - 120, y + 6), name, 31, TEXT, "SemiBold")
        txt(d, (W - 120, y + 44), sub, 24, MUTED)
        d.line([115, y+34, 135, y+54], fill=MUTED, width=4); d.line([135, y+34, 115, y+54], fill=MUTED, width=4)
        y += 102
    # pick + send
    rr(d, (50, 1095, W - 50, 1195), 28, fill=PANEL2, outline=LINE, width=2)
    center(d, W // 2, 1145, "اختر ملفات من الموبايل", 34, TEXT, "SemiBold")
    grad_rr(img, (50, 1225, W - 50, 1345), 30)
    d = ImageDraw.Draw(img)
    center(d, W // 2, 1285, "إرسال إلى جهاز الكمبيوتر", 42, DARK, "Bold")
    # updates card
    rr(d, (50, 1385, W - 50, 1625), 34, fill=PANEL, outline=LINE, width=2)
    txt(d, (W - 90, 1415), "التحديثات", 36, TEXT, "Bold")
    txt(d, (W - 90, 1472), "أنت على أحدث إصدار", 29, TEAL, "SemiBold")
    txt(d, (W - 90, 1518), "التحديثات توصلك من جوه التطبيق، من غير روابط.", 27, MUTED)
    grad_rr(img, (90, 1548, W - 90, 1608), 24)
    d = ImageDraw.Draw(img)
    center(d, W // 2, 1576, "حدّث النسخة", 32, DARK, "Bold")
    center(d, W // 2, 1645, "النقل داخل شبكتك المحلية ومشفّر، من غير إنترنت", 26, MUTED)
    center(d, W // 2, 1695, "واصل إصدار ١٫٣٫١", 26, MUTED)
    img.save("/home/hatch/workspace/your_files/wasel/wasel-phone.png")

def windows():
    W, H = 1600, 1120
    img = bg(W, H); d = ImageDraw.Draw(img)
    # header: logo + title/tagline share the same right edge
    logo(img, d, W - 144, 52, 84)
    txt(d, (W - 168, 46), "واصل.", 58, TEXT, "Bold")
    txt(d, (W - 168, 124), "نقل الملفات من الموبايل للكمبيوتر من غير ما تسحب من الباقة", 28, MUTED)
    # pills: text vertically centered inside each pill
    rr(d, (1180, 188, 1540, 252), 32, fill=PANEL, outline=TEAL, width=2)
    center(d, 1360, 218, "اتصال مشفّر", 29, TEAL, "SemiBold")
    rr(d, (620, 188, 1150, 252), 32, fill=PANEL, outline=LINE, width=2)
    d.ellipse([1088, 208, 1112, 232], fill=LIME)
    center(d, 850, 218, "متصل بالموبايل وجاهز للنقل", 29, TEXT, "SemiBold")
    # connected banner: dot + text on one centered line
    rr(d, (60, 282, 1540, 362), 26, fill=(16, 42, 34), outline=LIME, width=2)
    d.ellipse([1472, 310, 1500, 338], fill=LIME)
    txt(d, (1448, 300), "الموبايل متصل الآن، اتصال مشفّر وجاهز لاستقبال الملفات", 34, TEXT, "Bold")
    # QR card (right), consistent 44px inner padding
    rr(d, (880, 398, 1540, 1010), 36, fill=PANEL, outline=LINE, width=2)
    txt(d, (1496, 434), "امسح الرمز مرة واحدة بس", 40, TEXT, "Bold")
    txt(d, (1496, 498), "افتح تطبيق واصل على الموبايل وامسح الرمز ده.", 28, MUTED)
    txt(d, (1496, 542), "فيه بصمة تشفير الكمبيوتر، فملفاتك بتسافر مشفّرة.", 28, MUTED)
    qr(d, 1060, 628, 300)
    # transfers card (left): name right, state left, bar full inner width
    rr(d, (60, 398, 840, 742), 36, fill=PANEL, outline=LINE, width=2)
    txt(d, (796, 434), "الملفات الواصلة", 40, TEXT, "Bold")
    rows = [("صورة العيلة", "وصلت بنجاح", 1.0),
            ("فيديو الرحلة", "بيتنقل الآن", 0.62)]
    y = 522
    for name, state, p in rows:
        txt(d, (796, y), name, 32, TEXT, "SemiBold")
        d.text((104, y + 4), state, font=font(26), fill=MUTED, anchor="la",
               direction="rtl", language="ar")
        rr(d, (104, y + 58, 796, y + 74), 8, fill=(10, 19, 34))
        if p > 0:
            grad_rr(img, (796 - int(692 * p), y + 58, 796, y + 74), 8)
            d = ImageDraw.Draw(img)
        y += 112
    # updates card: heading, status, wide button with centered text
    rr(d, (60, 772, 840, 1010), 36, fill=PANEL, outline=LINE, width=2)
    txt(d, (796, 804), "التحديثات", 38, TEXT, "Bold")
    txt(d, (796, 862), "أنت على أحدث إصدار", 29, TEAL, "SemiBold")
    rr(d, (456, 920, 796, 984), 24, fill=PANEL2, outline=LINE, width=2)
    center(d, 626, 950, "حدّث النسخة", 29, TEXT, "SemiBold")
    center(d, W // 2, 1068, "النقل داخل شبكتك المحلية مباشرة ومشفّر، واصل إصدار ١٫٣٫١", 26, MUTED)
    img.save("/home/hatch/workspace/your_files/wasel/wasel-windows.png")

phone(); windows()
print("done")
