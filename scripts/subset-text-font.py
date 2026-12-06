"""Subset the pinned Noto Sans SC source for OneCut's bundled font."""

import sys

from fontTools import subset
from fontTools.ttLib import TTFont

source, target = sys.argv[1:]
font = TTFont(source, recalcTimestamp=False)
options = subset.Options()
options.layout_features = ["*"]
options.name_IDs = ["*"]
chars = set(range(0x20, 0x100)) | set(range(0x3000, 0x3040))
chars.update(range(0xFF01, 0xFF61))
chars.update(ord(c) for c in "—–…·€“”‘’")
for hi in range(0xA1, 0xF8):
    for lo in range(0xA1, 0xFF):
        chars.update(map(ord, bytes((hi, lo)).decode("gb2312", errors="ignore")))

subsetter = subset.Subsetter(options=options)
subsetter.populate(unicodes=chars)
subsetter.subset(font)
for entry in font["name"].names:
    if entry.nameID in {1, 3, 4, 6, 16, 21, 25}:
        name = entry.toUnicode()
        name = name.replace("Noto Sans SC", "OneCut Sans SC")
        name = name.replace("NotoSansSC", "OneCutSansSC")
        entry.string = name.encode(entry.getEncoding())
if "fvar" in font:
    for instance in font["fvar"].instances:
        instance.postscriptNameID = 0xFFFF
font.save(target)
