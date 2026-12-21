# Voice-over with Microsoft Edge's online voices (pip install edge-tts). The text is sent to Microsoft.
# usage: python tts_edge.py narration-zh.json audio/vo [voice] [rate]
#   voice: zh-CN-XiaoxiaoNeural (default), zh-CN-YunxiNeural, … — list them with: edge-tts --list-voices
#   rate:  e.g. +0% (default), -5%
import asyncio, json, os, sys
import edge_tts

lines, out = json.load(open(sys.argv[1])), sys.argv[2]
voice = sys.argv[3] if len(sys.argv) > 3 else "zh-CN-XiaoxiaoNeural"
rate = sys.argv[4] if len(sys.argv) > 4 else "+0%"
os.makedirs(out, exist_ok=True)

async def main():
    for key, text in lines.items():
        await edge_tts.Communicate(text, voice, rate=rate).save(f"{out}/{key}.mp3")
        print(key, text)

asyncio.run(main())
