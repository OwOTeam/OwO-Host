# Voice-over with Microsoft Edge's online voices (pip install edge-tts). The text is sent to Microsoft.
# Reads narration-<lang>.json and writes audio/<lang>/vo/<id>.mp3; PROMO_LANG picks zh (default), en or xhs.
# xhs speaks the zh lines, with those in narration-xhs.json in their place.
# usage: python tts_edge.py [voice] [rate]
#   voice: zh-CN-XiaoxiaoNeural for zh, en-US-AvaMultilingualNeural for en — list them with: edge-tts --list-voices
#   rate:  e.g. +0% (default), -5%
import asyncio, json, os, sys
import edge_tts

lang = os.environ.get("PROMO_LANG", "zh")
read = lambda name: json.load(open(f"narration-{name}.json", encoding="utf-8"))
lines, out = {**read("zh"), **read("xhs")} if lang == "xhs" else read(lang), f"audio/{lang}/vo"
voice = sys.argv[1] if len(sys.argv) > 1 else "en-US-AvaMultilingualNeural" if lang == "en" else "zh-CN-XiaoxiaoNeural"
rate = sys.argv[2] if len(sys.argv) > 2 else "+0%"
os.makedirs(out, exist_ok=True)

async def main():
    for key, text in lines.items():
        await edge_tts.Communicate(text, voice, rate=rate).save(f"{out}/{key}.mp3")
        print(key, "done")

asyncio.run(main())
