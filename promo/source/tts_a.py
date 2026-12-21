# Voice A: CosyVoice2 zero-shot on the repo's own Mandarin prompt. Each line is split at its punctuation,
# every clause is generated on its own and checked, and the clauses are joined with set pauses.
# usage: tts_a.py lines.json out_dir
import json, os, re, sys, numpy as np, torch, torchaudio
R = os.environ["COSYVOICE_RUNTIME"]  # the runtime folder of an owo-ai-studio install
for p in (R + "/CosyVoice", R + "/CosyVoice/third_party/Matcha-TTS"):
    sys.path.insert(0, p)
from cosyvoice.cli.cosyvoice import CosyVoice2
lines, out = json.load(open(sys.argv[1])), sys.argv[2]
prompt, prompt_text = R + "/CosyVoice/asset/zero_shot_prompt.wav", "希望你以后能够做的比我还好呦。"
PAUSE = {"、": 0.12, "，": 0.24, "？": 0.32, "。": 0.0, "！": 0.0}
m = CosyVoice2(R + "/cosyvoice/pretrained_models/CosyVoice2-0.5B", load_jit=False, load_trt=False, fp16=True)
SR = m.sample_rate

def units(text):
    return len(re.findall(r"[\u4e00-\u9fff]", text)) + 1.6 * len(re.findall(r"[A-Za-z]+", text))
def trim(x):
    loud = np.nonzero(np.abs(x) > 0.01)[0]
    return x[max(0, loud[0] - int(0.02 * SR)): loud[-1] + int(0.06 * SR)] if len(loud) else x[:0]
def voiced(x):
    n = int(0.04 * SR); hop = n // 2; v = a = 0
    for i in range(0, len(x) - n, hop):
        f = x[i:i + n] - x[i:i + n].mean()
        if np.sqrt((f ** 2).mean()) < 0.01: continue
        a += 1
        c = np.correlate(f, f, "full")[n - 1:]; c /= c[0] + 1e-9
        if c[int(SR / 400):int(SR / 80)].max() > 0.5: v += 1
    return v / max(a, 1)

import os; os.makedirs(out, exist_ok=True)
for key, text in lines.items():
    clauses = re.findall(r"[^，、。？！]+[，、。？！]?", text)
    parts = []
    for c in clauses:
        best = None
        for attempt in range(4):
            gen = m.inference_zero_shot(c, prompt_text, prompt, stream=False)
            x = trim(torch.cat([g["tts_speech"] for g in gen], dim=1)[0].float().numpy())
            rate, vr = units(c) / max(len(x) / SR, 0.05), voiced(x)
            score = abs(rate - 4.0) + (0 if vr >= 0.5 else 10)
            if best is None or score < best[0]: best = (score, x, rate, vr)
            if 2.8 <= rate <= 5.4 and vr >= 0.5: break
        _, x, rate, vr = best
        parts.append(x); parts.append(np.zeros(int(PAUSE.get(c[-1], 0.18) * SR)))
        print(f"  {key} {c} rate {rate:.1f} voiced {vr:.0%} tries {attempt + 1}")
    wav = np.concatenate(parts)
    torchaudio.save(f"{out}/{key}.wav", torch.from_numpy(wav[None]).float(), SR)
    print(key, round(len(wav) / SR, 2), "s")
