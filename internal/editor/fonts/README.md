# Embedded fonts

The three fonts are distributed under the SIL Open Font License 1.1. Each
font's copyright and license are in the adjacent OFL file.

| Family | Distribution | SHA-256 |
| --- | --- | --- |
| OneCut Sans SC | [Noto Sans SC](https://github.com/google/fonts/tree/4662aa00aa3cbe69de11428b65ead922c2ab9683/ofl/notosanssc), renamed and subset to GB2312, Latin-1 and additional punctuation. The source's variable weights are retained. | `01216f252fae23439226b00d158e24e416997990f286157dba346dd78efbd68f` |
| Pacifico | [Pacifico Regular](https://github.com/google/fonts/tree/4662aa00aa3cbe69de11428b65ead922c2ab9683/ofl/pacifico), as published. | `5b6c0d5334a7bf77dea52b975c5a0c408878c0f7115ed5b6fb151f634b7bf701` |
| Bebas Neue | [Bebas Neue Regular](https://github.com/google/fonts/tree/4662aa00aa3cbe69de11428b65ead922c2ab9683/ofl/bebasneue), as published. | `08e4623805102d819f58601e46e345648846075e363b2ceb23313c2d1c83ec73` |

Regenerate the Chinese subset with `scripts/subset-text-font.py` and the pinned
Noto Sans SC variable TTF. System font fallback covers characters outside the
subset when those glyphs are available locally.
