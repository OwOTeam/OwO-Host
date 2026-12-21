# Voice-over with Microsoft Edge's online voices (pip install edge-tts). The text is sent to Microsoft.
# Reads narration-<lang>.json and writes audio/<lang>/vo/<id>.mp3; PROMO_LANG picks zh (default) or en.
# usage: python tts_edge.py [voice] [rate]
#   voice: zh-CN-XiaoxiaoNeural for zh, en-US-AvaMultilingualNeural for en — list them with: edge-tts --list-voices
#   rate:  e.g. +0% (default), -5%
import asyncio, json, os, sys
import edge_tts

lang = os.environ.get("PROMO_LANG", "zh")
lines, out = json.load(open(f"narration-{lang}.json", encoding="utf-8")), f"audio/{lang}/vo"
voice = sys.argv[1] if len(sys.argv) > 1 else {"zh": "zh-CN-XiaoxiaoNeural", "en": "en-US-AvaMultilingualNeural"}[lang]
rate = sys.argv[2] if len(sys.argv) > 2 else "+0%"
os.makedirs(out, exist_ok=True)

async def main():
    for key, text in lines.items():
        await edge_tts.Communicate(text, voice, rate=rate).save(f"{out}/{key}.mp3")
        print(key, "done")

asyncio.run(main())
