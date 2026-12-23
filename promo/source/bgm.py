# An original background track, synthesised from scratch, then mixed under the voice-over.
# usage: python bgm.py   (PROMO_LANG picks zh, en or xhs; reads timeline-<lang>.json and audio/<lang>/vo48, writes audio/<lang>/{bgm,voice,mix}.wav)
import json, os, struct, wave, numpy as np
lang = os.environ.get("PROMO_LANG", "zh")
tl = json.load(open(f"timeline-{lang}.json")); out = f"audio/{lang}"; vo_dir = f"{out}/vo48"
SR = 48000; TOTAL = tl["total"] + 0.3; N = int(TOTAL * SR)
seg = {s["id"]: s for s in tl["segs"]}
DROP = seg["03"]["start"]                       # drums come in with the logo reveal
BREAK = (seg["14"]["start"], seg["15"]["start"])  # lighter drums under the security checklist
BPM = 96; BEAT = 60 / BPM; BAR = 4 * BEAT
# Grid starts so that a bar line falls exactly on the drop.
T0 = DROP - BAR * round(DROP / BAR)
rng = np.random.default_rng(7)
f = lambda m: 440 * 2 ** ((m - 69) / 12)
def biquad(x, b, a):
    """A second-order filter applied through its frequency response; the output is clamped to ±1."""
    n = len(x); m = 1 << int(np.ceil(np.log2(n + 2 * SR)))  # room for the filter to ring out
    z = np.exp(-2j * np.pi * np.arange(m // 2 + 1) / m)
    H = (b[0] + b[1] * z + b[2] * z * z) / (a[0] + a[1] * z + a[2] * z * z)
    return np.clip(np.fft.irfft(np.fft.rfft(x, m) * H, m)[:n], -1, 1)
def coef(hz, q):
    w = 2 * np.pi * hz / SR; alpha = np.sin(w) / 2 / q
    return np.cos(w), alpha, (1 + alpha, -2 * np.cos(w), 1 - alpha)
def lp(x, hz): c, _, a = coef(hz, 0.707); return biquad(x, ((1 - c) / 2, 1 - c, (1 - c) / 2), a)
def hp(x, hz): c, _, a = coef(hz, 0.707); return biquad(x, ((1 + c) / 2, -1 - c, (1 + c) / 2), a)
def bp(x, hz, q=0.9): _, al, a = coef(hz, q); return biquad(x, (al, 0, -al), a)
def load(path):
    with wave.open(path) as w:
        return np.frombuffer(w.readframes(w.getnframes()), "<i2") / 32768
def save(path, x):  # channels × samples, as 32-bit float WAV
    d = np.asarray(x, "<f4").T.tobytes(); ch = len(x)
    with open(path, "wb") as f:
        f.write(b"RIFF" + struct.pack("<I", 36 + len(d)) + b"WAVEfmt " + struct.pack("<IHHIIHH", 16, 3, ch, SR, SR * ch * 4, ch * 4, 32) + b"data" + struct.pack("<I", len(d)) + d)
L = np.zeros(N); R = np.zeros(N)
def add(buf, start, gain=1.0, pan=0.0):
    i = int(start * SR)
    if i >= N or i + len(buf) <= 0: return
    a, b = max(0, i), min(N, i + len(buf)); seg_ = buf[a - i:b - i] * gain
    L[a:b] += seg_ * (1 - max(0, pan)); R[a:b] += seg_ * (1 + min(0, pan))
def env(n, att, dec_tau):
    t = np.arange(n) / SR
    return np.minimum(1, t / max(att, 1e-4)) * np.exp(-t / dec_tau)

# C – G – Am – F, with every fourth phrase going F – G – Em – Am.
A = [(48, [60, 64, 67, 72]), (43, [59, 62, 67, 71]), (45, [60, 64, 69, 72]), (41, [60, 65, 69, 72])]
B = [(41, [60, 65, 69, 72]), (43, [59, 62, 67, 71]), (40, [59, 64, 67, 71]), (45, [60, 64, 69, 72])]
bars = []
t = T0
while t < TOTAL:
    k = len(bars); phrase = B if (k // 4) % 4 == 3 else A
    bars.append((t, *phrase[k % 4])); t += BAR

def pad_note(freq, dur, detune):
    n = int((dur + 0.8) * SR); tt = np.arange(n) / SR
    w = sum(np.sin(2 * np.pi * freq * h * (1 + detune) * tt + h) / h ** 1.6 for h in range(1, 9))
    e = np.minimum(1, tt / 0.35) * np.where(tt < dur, 1, np.exp(-(tt - dur) / 0.35))
    return w * e
for (bt, root, chord) in bars:
    for m in chord[:3]:
        add(pad_note(f(m), BAR, +0.003), bt, 0.05, -0.5)
        add(pad_note(f(m), BAR, -0.003), bt, 0.05, +0.5)

# pluck arpeggio, 8ths, with a dotted-eighth echo on the other side
def pluck(freq):
    n = int(0.7 * SR); tt = np.arange(n) / SR
    return (np.sin(2 * np.pi * freq * tt) + 0.35 * np.sin(4 * np.pi * freq * tt) + 0.12 * np.sin(6 * np.pi * freq * tt)) * env(n, 0.004, 0.22)
order = [0, 2, 1, 3, 2, 1, 3, 2]
for (bt, root, chord) in bars:
    for i in range(8):
        m = chord[order[i]] + 12
        s = bt + i * BEAT / 2
        g = 0.11 if s >= DROP else 0.08 * min(1, max(0.25, s / DROP))
        add(pluck(f(m)), s, g, -0.25); add(pluck(f(m)), s + 0.75 * BEAT, g * 0.35, 0.45)

# drums and bass from the drop on
def kick():
    n = int(0.45 * SR); tt = np.arange(n) / SR
    ph = 2 * np.pi * np.cumsum(45 + 95 * np.exp(-tt / 0.03)) / SR
    return np.sin(ph) * env(n, 0.001, 0.16)
def noise_hit(dec, lo=None, hi=None, center=None):
    n = int(dec * 6 * SR); x = rng.standard_normal(n) * env(n, 0.0008, dec)
    if center: x = bp(x, center)
    if hi: x = hp(x, hi)
    return x
K, CL, HH, OH = kick(), noise_hit(0.07, center=1800), noise_hit(0.018, hi=7000), noise_hit(0.07, hi=6500)
kick_times = []
for (bt, root, chord) in bars:
    if bt < DROP - 1e-6: continue
    light = BREAK[0] <= bt < BREAK[1]
    for b in ([0, 2] if light else [0, 1.5, 2]):
        add(K, bt + b * BEAT, 0.55); kick_times.append(bt + b * BEAT)
    for b in [1, 3]:
        add(CL, bt + b * BEAT, 0.0 if light else 0.32, 0.1)
    for i in range(8):
        add(OH if i % 2 else HH, bt + i * BEAT / 2, (0.05 if i % 2 else 0.07) * (0.6 if light else 1), 0.35 if i % 2 else -0.2)
    # bass: root on 8ths with a little drive
    for i in range(8):
        n = int(BEAT / 2 * SR); tt = np.arange(n) / SR
        b_ = np.tanh(1.6 * np.sin(2 * np.pi * f(root) * tt)) * env(n, 0.003, 0.12)
        add(b_, bt + i * BEAT / 2, 0.16 if i % 2 else 0.2)
# riser into the drop
n = int(2.0 * SR); tt = np.arange(n) / SR
rise = bp(rng.standard_normal(n), 2500) * (tt / 2.0) ** 2
add(rise, DROP - 2.0, 0.35)
add(noise_hit(0.6, hi=3000), DROP, 0.12)

# sidechain pump from the kicks on everything melodic
pump = np.ones(N)
for kt in kick_times:
    i = int(kt * SR); m = int(0.3 * SR)
    if i < N: pump[i:i + m] = np.minimum(pump[i:i + m], 1 - 0.35 * np.exp(-np.arange(min(m, N - i)) / SR / 0.09))
L *= pump; R *= pump
L, R = lp(L, 9000), lp(R, 9000)
# intro filter opening, outro fade
tt = np.arange(N) / SR
intro = np.clip(tt / DROP, 0, 1)
for ch in (L, R): pass
Lf, Rf = lp(L, 1800), lp(R, 1800)
L = Lf * (1 - intro) + L * intro; R = Rf * (1 - intro) + R * intro
fade = np.clip((TOTAL - tt) / 3.0, 0, 1) * np.clip(tt / 0.4, 0, 1)
L *= fade; R *= fade
bgm = np.stack([L, R]); bgm /= np.abs(bgm).max() + 1e-9

# voice track
voice = np.zeros(N)
for s in tl["segs"]:
    w = load(f"{vo_dir}/{s['id']}.wav")
    i = int((s["start"] + tl["lead"]) * SR); voice[i:i + len(w)] += w[:N - i]
voice = hp(voice, 90); voice /= np.abs(voice).max() + 1e-9
# duck the music while someone speaks
presence = np.abs(voice) > 0.02
k = int(0.35 * SR)
cs = np.cumsum(np.concatenate([[0], presence.astype(float)]))
near = (cs[np.minimum(np.arange(N) + k, N)] - cs[np.maximum(np.arange(N) - k, 0)]) > 0
duck = lp(lp(near.astype(float), 3.0), 3.0)
music_gain = 0.28 - 0.15 * np.clip(duck, 0, 1)
mix = np.stack([voice * 0.9 + bgm[0] * music_gain, voice * 0.9 + bgm[1] * music_gain])
mix /= np.abs(mix).max() / 0.89
save(f"{out}/bgm.wav", bgm * 0.8)
save(f"{out}/voice.wav", voice[None] * 0.9)
save(f"{out}/mix.wav", mix)
print("bars", len(bars), "drop", round(DROP, 2), "len", round(TOTAL, 2))
