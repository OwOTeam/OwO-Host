# Share of active 40 ms frames whose autocorrelation shows a clear pitch (80–400 Hz): speech scores high, noise low.
import sys, numpy as np, torchaudio
for path in sys.argv[1:]:
    w, sr = torchaudio.load(path); x = w[0].numpy()
    n = int(0.04 * sr); hop = n // 2; v = a = 0
    for i in range(0, len(x) - n, hop):
        f = x[i:i + n] - x[i:i + n].mean()
        if np.sqrt((f ** 2).mean()) < 0.01: continue
        a += 1
        c = np.correlate(f, f, "full")[n - 1:]; c /= c[0] + 1e-9
        lo, hi = int(sr / 400), int(sr / 80)
        if c[lo:hi].max() > 0.5: v += 1
    print(f"{path}: voiced {v / max(a, 1):.0%} of {a} active frames")
