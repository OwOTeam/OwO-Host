#!/usr/bin/env bash
# Puts video-only.mp4 and audio/<lang>/mix.wav together at -14 LUFS (peaks limited to about -1.5 dBFS).
# usage: ./mux.sh out.mp4
set -euo pipefail
FF=${FFMPEG:-ffmpeg}
MIX=audio/${PROMO_LANG:-zh}/mix.wav
I=$("$FF" -hide_banner -i "$MIX" -af ebur128 -f null - 2>&1 | awk '/^ +I:/{v=$2} END{print v}')
G=$(python3 -c "print(round(-14 - ($I), 2))")
"$FF" -loglevel error -y -i video-only.mp4 -i "$MIX" -map 0:v -map 1:a -c:v copy \
  -af "volume=${G}dB,alimiter=limit=0.84:level=false" -ar 48000 -c:a aac -b:a 192k -shortest -movflags +faststart "$1"
echo "wrote $1 (mix was $I LUFS, gain $G dB)"
