# Share of active 40 ms frames whose autocorrelation shows a clear pitch (80–400 Hz): speech scores high, noise low.
import os, subprocess, sys, numpy as np
FF, sr = os.environ.get("FFMPEG", "ffmpeg"), 48000
for path in sys.argv[1:]:
    x = np.frombuffer(subprocess.run([FF, "-loglevel", "error", "-i", path, "-ac", "1", "-ar", str(sr), "-f", "f32le", "-"], check=True, capture_output=True).stdout, np.float32)
    n = int(0.04 * sr); hop = n // 2; v = a = 0
    for i in range(0, len(x) - n, hop):
        f = x[i:i + n] - x[i:i + n].mean()
        if np.sqrt((f ** 2).mean()) < 0.01: continue
        a += 1
        c = np.correlate(f, f, "full")[n - 1:]; c /= c[0] + 1e-9
        lo, hi = int(sr / 400), int(sr / 80)
        if c[lo:hi].max() > 0.5: v += 1
    print(f"{path}: voiced {v / max(a, 1):.0%} of {a} active frames")
