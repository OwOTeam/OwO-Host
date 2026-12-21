# 宣传视频制作脚本

OwO! Host 的竖屏宣传视频（1080×1920，小红书和 TikTok 用）。画面全部来自模拟面板和示例数据，不出现真实主机的名称、地址和硬件。

成品不进仓库：视频、封面、字幕、音频和截图都由下面的步骤重新生成，`.gitignore` 已排除。

## 需要什么

- 已构建的 `bin/owohost` 和 `bin/mock-vmrest`，以及 `web/node_modules`（`npm ci`），截图用。
- Chrome 或 Chromium：用 `CHROMIUM_PATH` 指定，不设时用 Playwright 自带的。
- ffmpeg（带 libx264）：不在 `PATH` 里时用 `FFMPEG` 指定。
- 配音二选一：
  - Edge 在线语音：`pip install edge-tts`。文案会发到微软的服务器合成。
  - 本机 CosyVoice2：需要 owo-ai-studio 的运行环境，用 `COSYVOICE_RUNTIME` 指向它的 `runtime` 目录。
- 配乐和混音：Python，装有 numpy、torch、torchaudio。

## 步骤

以下命令都在 `promo/source` 里运行。

1. **截图**。先启动模拟面板，再截图（端口 8790 和 8791）：

   ```sh
   node panel.mjs &
   node capture.mjs      # 写入 shots/；只重截某几张时加名字，如 node capture.mjs overview vms
   kill %1
   ```

2. **配音**。每句一个文件，文件名是 `narration-zh.json` 里的编号 01–19：

   ```sh
   python tts_edge.py narration-zh.json audio/vo                        # Edge，默认 zh-CN-XiaoxiaoNeural
   python tts_edge.py narration-zh.json audio/vo zh-CN-YunxiNeural -5%  # 换音色、放慢 5%
   ```

   在别的机器上配音时，把生成的 `audio/vo/` 拷回这里即可。

3. **时间轴**。转成 48 kHz、去掉首尾静音，再按每句的长度排好每个画面的停留时间：

   ```sh
   python3 timeline.py audio/vo
   ```

4. **配乐和混音**。原创配乐由代码合成，人声出现时自动压低：

   ```sh
   python bgm.py timeline.json audio/vo48 audio
   ```

5. **画面、合成、封面和字幕**：

   ```sh
   node render.mjs stills 20 60        # 可选：先看几帧，写入 frames/
   node render.mjs video video-only.mp4
   ./mux.sh ../owo-host-promo-zh.mp4   # 响度统一到 -14 LUFS
   node cover.mjs ..                   # 小红书和 TikTok 封面、SRT 字幕
   ```

## 文件

| 文件 | 作用 |
|---|---|
| `panel.mjs` | 启动模拟面板（steady 场景） |
| `capture.mjs` | 截取面板画面；主机、硬盘、WireGuard 等页面换成示例数据 |
| `narration-zh.json` | 配音文案，编号对应画面 |
| `tts_edge.py`、`tts_a.py` | Edge 配音；CosyVoice2 配音（逐个短句生成，再按标点补停顿） |
| `voiced.py` | 检查音频里有多少是正常人声，排查噪声 |
| `timeline.py` | 处理配音并生成时间轴 `timeline.json`、`timeline.js` |
| `bgm.py` | 合成配乐，和配音混在一起 |
| `comp.html` | 视频画面：每一帧由 `render(t)` 画出，字幕和标题也在这里改 |
| `render.mjs` | 逐帧截图并编码成视频 |
| `mux.sh` | 合并画面和声音 |
| `cover.html`、`cover.mjs` | 封面和 SRT 字幕 |

改字幕或标题：改 `comp.html` 里的 `SEG`；改配音文案：改 `narration-zh.json`，然后从第 2 步重做。
