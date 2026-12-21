"""Regenerate the four embedded face frames with Pillow; not needed to build Go."""
from pathlib import Path

from PIL import Image, ImageChops, ImageDraw, ImageFilter

W, H, SCALE = 480, 240, 3
BACKGROUND = '#0b111b'


def silhouette(dozing):
    mask = Image.new('L', (W * SCALE, H * SCALE))
    brush = ImageDraw.Draw(mask)

    def ellipse(x, y, rx, ry, color=255):
        brush.ellipse(tuple(round(v * SCALE) for v in (x-rx, y-ry, x+rx, y+ry)), fill=color)

    def stroke(a, b, c, e, width):
        points = []
        for j in range(61):
            t = j / 60
            u = 1 - t
            points.append(tuple(round(SCALE * (u**3*a[i] + 3*u*u*t*b[i] + 3*u*t*t*c[i] + t**3*e[i])) for i in (0, 1)))
        brush.line(points, fill=255, width=round(width*SCALE), joint='curve')
        for x, y in (a, e):
            ellipse(x, y, width/2, width/2)

    if dozing:
        stroke((98, 99), (125, 122), (151, 122), (178, 99), 10)
        stroke((302, 99), (329, 122), (355, 122), (382, 99), 10)
        stroke((104, 65), (126, 57), (150, 57), (172, 64), 8)
        stroke((308, 61), (333, 52), (354, 51), (376, 57), 8)
        stroke((211, 123), (224, 138), (255, 139), (271, 121), 8)
    else:
        ellipse(138, 97, 42, 39)
        ellipse(342, 97, 42, 39)
        ellipse(150, 99, 16, 16, 0)
        ellipse(354, 99, 16, 16, 0)
        stroke((102, 40), (124, 38), (149, 46), (172, 45), 10)
        stroke((307, 35), (329, 30), (354, 22), (377, 24), 10)
        stroke((200, 122), (217, 144), (261, 142), (280, 113), 9)
    return mask.resize((W, H), Image.Resampling.LANCZOS)


def render_mask(mask, pixelated, dozing):
    if pixelated:
        cells = Image.new('L', mask.size)
        led = ImageDraw.Draw(cells)
        for y in range(0, H-5, 6):
            for x in range(0, W-5, 6):
                level = mask.getpixel((x+2, y+2))
                if level >= 105:
                    led.rectangle((x, y, x+4, y+4), fill=round(level*(0.88+((x+3*y)//6 % 6)/48)))
        mask = cells
    frame = Image.new('RGB', (W, H), BACKGROUND)
    frame.paste('#057f98', mask=mask.filter(ImageFilter.GaussianBlur(5)).point(lambda v: v//2))
    frame.paste('#5bd0e2' if dozing else '#72edff', mask=mask)
    return frame


def render(pixelated, dozing):
    upper_mask = silhouette(dozing)
    smile_region = (188, 0, 292, H)
    smile_mask = Image.new('L', (W, H))
    smile_mask.paste(upper_mask.crop(smile_region), smile_region[:2])
    upper_mask.paste(0, smile_region)

    # Move the finished smile so the pixelated grid and glow move with it.
    upper = render_mask(upper_mask, pixelated, dozing)
    smile = render_mask(smile_mask, pixelated, dozing)
    lowered = Image.new('RGB', (W, H), BACKGROUND)
    lowered.paste(smile, (0, 56 if dozing else 57))
    return ImageChops.lighter(upper, lowered)


if __name__ == '__main__':
    dir_path = Path(__file__).resolve().parent
    for style in ('pixelated', 'smooth'):
        for pose in ('awake', 'dozing'):
            render(style == 'pixelated', pose == 'dozing').save(dir_path / f'{style}-{pose}.png', optimize=True)
