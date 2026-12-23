# 宣传视频制作脚本

OwO! Host 的竖屏宣传视频，有中文、英文和小红书三版（1080×1920）。小红书不许出现站外信息，所以那一版没有仓库地址、网址和能扫的二维码；发布文案在 [post-xhs.md](post-xhs.md)。画面全部来自模拟面板和示例数据，不出现真实主机的名称、地址和硬件。

成品不进仓库：视频、封面、字幕、音频和截图都由下面的步骤重新生成，`.gitignore` 已排除。

## 需要什么

- 已构建的 `web/dist`、`bin/owohost` 和 `bin/mock-vmrest`，以及 `web/node_modules`（`npm ci`），截图用。
- Chrome 或 Chromium：用 `CHROMIUM_PATH` 指定，不设时用 Playwright 自带的。
- ffmpeg（带 libx264）：不在 `PATH` 里时用 `FFMPEG` 指定。
- `qrencode`：截 WireGuard 二维码用。没有时，用 `QRCODE_FROM` 指向一个装有 npm 包 `qrcode` 的项目目录。
- Python，装有 numpy：配乐和混音用。
- 配音二选一：
  - Edge 在线语音：`pip install edge-tts`。文案会发到微软的服务器合成。
  - 本机 CosyVoice2（只有中文）：需要 owo-ai-studio 的运行环境，用 `COSYVOICE_RUNTIME` 指向它的 `runtime` 目录。

在 Windows 上用 Git Bash 运行。那里的面板用 Windows 账户登录，所以 `panel.mjs` 会在临时目录另外编译一个带演示账户的面板（需要 Go），只供本机截图，用完可以删掉。

## 步骤

以下命令都在 `promo/source` 里运行。默认做中文版；做英文版时先运行 `export PROMO_LANG=en`，做小红书版时先运行 `export PROMO_LANG=xhs`，再执行同样的步骤。各版的截图、音频和时间轴分开存放。

1. **截图**。先启动模拟面板，看到 `ready on 8790` 后再截图（端口 8790 和 8791）：

   ```sh
   node panel.mjs &
   node capture.mjs      # 写入 shots/<语言>/；只重截某几张时加名字，如 node capture.mjs overview vms
   kill %1
   ```

2. **配音**。每句一个文件，文件名是 `narration-<语言>.json` 里的编号 01–19，写入 `audio/<语言>/vo/`：

   ```sh
   python tts_edge.py                       # 中文 zh-CN-XiaoxiaoNeural，英文 en-US-AvaMultilingualNeural
   python tts_edge.py zh-CN-YunxiNeural -5% # 换音色、放慢 5%
   python tts_a.py narration-zh.json audio/zh/vo  # 或者用 CosyVoice2
   ```

   在别的机器上配音时，把生成的 `audio/<语言>/vo/` 拷回这里即可。

3. **时间轴**。转成 48 kHz、去掉首尾静音，再按每句的长度排好每个画面的停留时间：

   ```sh
   python timeline.py
   ```

4. **配乐和混音**。原创配乐由代码合成，人声出现时自动压低：

   ```sh
   python bgm.py
   ```

5. **画面、合成、封面和字幕**：

   ```sh
   node render.mjs stills 20 60        # 可选：先看几帧，写入 frames/
   node render.mjs video video-only.mp4
   ./mux.sh ../owo-host-promo-zh.mp4   # 响度统一到 -14 LUFS；另外两版把 zh 换成 en 或 xhs
   node cover.mjs ..                   # 小红书和 TikTok 封面、SRT 字幕
   ```

## 文件

| 文件 | 作用 |
|---|---|
| `common.mjs` | 几个 Node 脚本共用的语言、路径和浏览器设置 |
| `panel.mjs`、`demo-logon.go.txt` | 启动模拟面板（steady 场景）；Windows 上截图用的演示账户 |
| `capture.mjs` | 截取面板画面；主机、硬盘、WireGuard 等页面换成示例数据 |
| `narration-zh.json`、`narration-en.json` | 配音文案，编号对应画面 |
| `narration-xhs.json` | 小红书版和中文版不同的配音文案，其余沿用中文版 |
| `text.js` | 画面和封面上的全部文字，以及各语言的出现时间和高亮位置 |
| `tts_edge.py`、`tts_a.py` | Edge 配音；CosyVoice2 配音（逐个短句生成，再按标点补停顿） |
| `voiced.py` | 检查音频里有多少是正常人声，排查噪声 |
| `timeline.py` | 处理配音并生成时间轴 `timeline-<语言>.json` 和 `.js` |
| `bgm.py` | 合成配乐，和配音混在一起 |
| `comp.html` | 视频画面：每一帧由 `render(t)` 画出 |
| `render.mjs` | 逐帧截图并编码成视频，分四段同时进行 |
| `mux.sh` | 合并画面和声音 |
| `cover.html`、`cover.mjs` | 封面和 SRT 字幕 |

改字幕或标题：改 `text.js`（小红书版沿用中文版，只改 `TEXT.xhs` 里的几项）；改配音文案：改 `narration-<语言>.json`，然后从第 2 步重做。换音色或文案后，检查 `text.js` 里的 `cues` 是否还跟得上语音。
