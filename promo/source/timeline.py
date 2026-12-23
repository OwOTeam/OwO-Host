# Turns the voice clips into 48 kHz mono WAVs trimmed of silence (audio/<lang>/vo48), then sets each segment's
# length: lead-in, the line, then time to look at the screen. Writes timeline-<lang>.json and .js.
# usage: python3 timeline.py [voice_dir]   (default audio/<lang>/vo; PROMO_LANG picks zh, en or xhs; one <id>.wav or <id>.mp3 per line, ids 01–19)
import glob, json, os, subprocess, sys, wave
FF = os.environ.get("FFMPEG", "ffmpeg")
lang = os.environ.get("PROMO_LANG", "zh")
audio = f"audio/{lang}"
src = sys.argv[1] if len(sys.argv) > 1 else f"{audio}/vo"
os.makedirs(f"{audio}/vo48", exist_ok=True)
trim = "silenceremove=start_periods=1:start_threshold=-45dB,areverse,silenceremove=start_periods=1:start_threshold=-45dB,areverse"
for path in sorted(glob.glob(f"{src}/*.wav") + glob.glob(f"{src}/*.mp3")):
    key = os.path.splitext(os.path.basename(path))[0]
    subprocess.run([FF, "-loglevel", "error", "-y", "-i", path, "-af", trim, "-ar", "48000", "-ac", "1", "-c:a", "pcm_s16le", f"{audio}/vo48/{key}.wav"], check=True)

LEAD = 0.35
# id: (minimum seconds, seconds of viewing after the line ends)
rules = {"01": (5.0, 0.8), "02": (4.8, 0.7), "03": (4.6, 0.7), "11": (4.4, 1.6), "16": (4.4, 1.0), "17": (5.4, 1.4), "19": (5.8, 2.0)}
segs, t = [], 0.0
for i in range(1, 20):
    k = f"{i:02d}"
    with wave.open(f"{audio}/vo48/{k}.wav") as w:
        v = w.getnframes() / w.getframerate()
    lo, tail = rules.get(k, (5.0, 1.5))
    d = round(max(lo, LEAD + v + tail), 2)
    segs.append({"id": k, "start": round(t, 2), "dur": d, "voice": round(v, 2)})
    t += d
tl = {"lead": LEAD, "total": round(t, 2), "segs": segs}
json.dump(tl, open(f"timeline-{lang}.json", "w"), indent=1)
open(f"timeline-{lang}.js", "w").write("window.TL = " + json.dumps(tl) + ";\n")
print("total", round(t, 2)); print(" ".join(f'{s["id"]}:{s["dur"]}' for s in segs))
