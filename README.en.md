# Link Downloader for macOS

[简体中文](README.md) · Apple Silicon · macOS 15 or later · [GPL-3.0](LICENSE)

Paste a Bilibili video ID, a share link or a QR code screenshot. Choose a quality, save a playlist, or use the scissors button to keep just the part you need. The app also supports YouTube, Douyin, TikTok, PikPak, Telegram and BitTorrent.

### [Download v2.9.2.1 for Mac (arm64 DMG)](https://github.com/MichaleMing/link-downloader-macos/releases/download/v2.9.2.1/LinkDownloader-2.9.2.1-macOS-arm64.dmg)

[Latest release and source](https://github.com/MichaleMing/link-downloader-macos/releases/latest) · [Report an issue](https://github.com/MichaleMing/link-downloader-macos/issues) · [Detailed guide in Chinese](使用说明-macOS.md)

Open the disk image and drag 链接解析下载器 into Applications. Quit any previous version before replacing it. The app is locally signed and has not been notarized by Apple. macOS may warn that it cannot verify the developer. The interface is in Chinese.

![Paste a link, select video quality, track progress and locate the file](docs/media/demo.gif)

*Recorded from the v2.9.2.1 interface using offline sample data.*

## Try a 30-second clip

1. Paste a link to a video you own in **解析新链接** and press Return.
2. Choose a resolution. Click the scissors and set the start to 1:00 and the end to 1:30 on a video longer than 90 seconds.
3. Start the download and open **下载** to check progress. The default folder is `~/Downloads/链接解析下载器`.

## More ways to save media

- Select episodes, pick individual gallery images, extract M4A audio or save available subtitles.
- Export Bilibili and YouTube comments to a spreadsheet.
- Browse a PikPak share before selecting files. Some originals require a signed-in account and a temporary transfer, which uses storage. Files in the trash may still count toward your quota.
- Select files in torrents or magnet links. For Telegram, supply your own API ID and hash and sign in.

Only save content you have permission to download. Availability and quality vary by source and account. Remove cookies, tokens, private links and account details from bug reports.

## Changes in 2.9.2.1

This release fixes segment handling during retries and resumes, checks available space before temporary PikPak transfers, and verifies Mac updates against the SHA-256 digest supplied by GitHub. The optional gh-proxy.com mirror is operated by a third party.

## Build from source

Use an Apple Silicon Mac with Python 3.12 and Go 1.27. Place executable arm64 builds of ffmpeg, ffprobe and deno in one directory and update the path below.

```bash
python3.12 -m venv .venv
source .venv/bin/activate
python -m pip install -r requirements.txt
export LINKDOWNLOADER_MEDIA_DIR="/path/to/media-tools"
bash tools/build_macos.sh
```

The app is built at `dist/链接解析下载器.app`.

## Credits

This independent macOS port by [MichaleMing](https://github.com/MichaleMing) is based on [MoyerZhang-Claude/link-downloader v2.9.2](https://github.com/MoyerZhang-Claude/link-downloader/tree/v2.9.2). The port adds Apple Silicon packaging, macOS integration, PikPak share support and BT acceleration. See the [change log](docs/CHANGES.md) and [upstream releases for Windows and Android](https://github.com/MoyerZhang-Claude/link-downloader/releases).
