#!/usr/bin/env python3
"""Render an asciicast v2 file (demo/record.py) to a GIF with Pillow.

Plain terminal text only: ANSI escapes are stripped, lines are drawn as
they appeared, and frame times come from the recording (long pauses are
capped so the GIF stays watchable; the .cast keeps the real timing).
Usage: render_gif.py demo.cast demo.gif
"""
import json, re, sys
from PIL import Image, ImageDraw, ImageFont

cast, out = sys.argv[1], sys.argv[2]
lines_src = open(cast).read().splitlines()
head = json.loads(lines_src[0]); cols, rows = head["width"], head["height"]
events = [json.loads(l) for l in lines_src[1:] if l.strip()]
ANSI = re.compile(r"\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07|\x1b[()][0-9A-B]|\r")
font = ImageFont.truetype("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf", 15)
cw = font.getlength("M"); ch = 19; pad = 14
W, H = int(cols * cw + pad * 2), rows * ch + pad * 2
BG, FG, DIM = (13, 17, 23), (230, 237, 243), (139, 148, 158)

def frame(text):
    img = Image.new("RGB", (W, H), BG); d = ImageDraw.Draw(img)
    ls = []
    for l in text.split("\n"):
        # Wrap like the terminal does, instead of cutting long lines off.
        ls += [l[i:i + cols] for i in range(0, max(len(l), 1), cols)]
    for i, l in enumerate(ls[-rows:]):
        d.text((pad, pad + i * ch), l, font=font, fill=DIM if l.startswith("#") else FG)
    return img

frames, durations, text, prev = [], [], "", 0.0
for t, kind, data in events:
    if kind != "o": continue
    gap = min(max(t - prev, 0.05), 1.2); prev = t
    if text: frames.append(frame(text)); durations.append(int(gap * 1000))
    text += ANSI.sub("", data)
frames.append(frame(text)); durations.append(4000)
frames[0].save(out, save_all=True, append_images=frames[1:], duration=durations, loop=0)
print(out, len(frames), "frames")
