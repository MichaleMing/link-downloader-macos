# macOS 版改动清单

## 2.9.2.1

修复断网重试和暂停续传时的分片处理。PikPak 在转存前估算空间、复查登录，退出时最多等待 4 秒保存正在续期的登录信息。Mac 更新可选 GitHub 或第三方镜像 gh-proxy.com，均按 GitHub 提供的 SHA-256 校验。校验通过后打开安装映像，拖到「应用程序」并选择替换。

## 2.9.2 桌面版同步

[上游更新记录](https://github.com/MoyerZhang-Claude/link-downloader/releases)涵盖 2.7.1 到 2.9.2。同步解析、队列、图集、历史、媒体处理、网盘和 Telegram 逻辑。Mac 版继续使用本机浏览器、钥匙串、访达及内置媒体工具。网盘引擎用 macOS 的独占改名操作保护同名文件。PikPak 沿用本项目的分享解析、授权和临时副本校验，BT 保留独立代理设置。

## 2.7.0 初版与上游的差异

2026-12-21 整理发布，适配与新增功能由 [@MichaleMing](https://github.com/MichaleMing) 完成。对照基准为 [MoyerZhang-Claude/link-downloader v2.7.0](https://github.com/MoyerZhang-Claude/link-downloader/tree/67fe15088655ec07648a2180d9f53d304fbf51e6)。本清单仅列出本仓库保留的源码及相关文件。原版 Windows 安装工程、Android 完整工程和宣传素材未纳入本次发布。

| 变动 | 文件 |
| --- | --- |
| 修改 | `.gitignore` |
| 修改 | `README.md` |
| 修改 | `app/app_update.py` |
| 修改 | `app/bili_dialog.py` |
| 修改 | `app/bilibili.py` |
| 修改 | `app/browser.py` |
| 修改 | `app/cloud_guide.py` |
| 修改 | `app/comment_ui.py` |
| 修改 | `app/config.py` |
| 修改 | `app/core.py` |
| 修改 | `app/core_update.py` |
| 修改 | `app/danmaku.py` |
| 修改 | `app/extractors.py` |
| 修改 | `app/fastfd.py` |
| 修改 | `app/gdrive.py` |
| 修改 | `app/gui.py` |
| 修改 | `app/history.py` |
| 修改 | `app/hotkey.py` |
| 修改 | `app/login_ui.py` |
| 修改 | `app/pan.py` |
| 修改 | `app/pan_ui.py` |
| 修改 | `app/runtime_update.py` |
| 修改 | `app/secure_store.py` |
| 修改 | `app/settings_dialog.py` |
| 修改 | `app/single_instance.py` |
| 修改 | `app/tg_ui.py` |
| 修改 | `app/theme.py` |
| 修改 | `build.spec` |
| 修改 | `main.py` |
| 修改 | `pan/README.md` |
| 修改 | `pan/cmd/pan-engine/lock_other.go` |
| 修改 | `pan/internal/account/account.go` |
| 修改 | `pan/internal/config/config.go` |
| 修改 | `pan/internal/core/accounts.go` |
| 修改 | `pan/internal/core/core.go` |
| 修改 | `pan/internal/engine/download.go` |
| 修改 | `pan/internal/engine/types.go` |
| 修改 | `pan/internal/provider/telegram/builtin/README.md` |
| 修改 | `pan/internal/provider/torrent/torrent.go` |
| 修改 | `pan/internal/queue/manager.go` |
| 修改 | `pan/internal/share/detect.go` |
| 修改 | `pan/internal/share/share.go` |
| 修改 | `requirements.txt` |
| 修改 | `tools/test_app_update.py` |
| 修改 | `tools/test_core_offline.py` |
| 新增 | `app/clip_http.py` |
| 新增 | `app/macos_hotkey.py` |
| 新增 | `app/macos_secrets.py` |
| 新增 | `app/platform_tools.py` |
| 新增 | `docs/CHANGES.md` |
| 新增 | `pan/cmd/pan-engine/lock_darwin.go` |
| 新增 | `pan/internal/provider/pikpak/api.go` |
| 新增 | `pan/internal/provider/pikpak/live_test.go` |
| 新增 | `pan/internal/provider/pikpak/login.go` |
| 新增 | `pan/internal/provider/pikpak/origin.go` |
| 新增 | `pan/internal/provider/pikpak/origin_test.go` |
| 新增 | `pan/internal/provider/pikpak/pikpak.go` |
| 新增 | `pan/internal/provider/pikpak/pikpak_test.go` |
| 新增 | `pan/internal/provider/pikpak/preview.go` |
| 新增 | `pan/internal/provider/pikpak/preview_test.go` |
| 新增 | `pan/internal/provider/pikpak/range.go` |
| 新增 | `pan/internal/provider/pikpak/range_test.go` |
| 新增 | `pan/internal/provider/pikpak/transfer.go` |
| 新增 | `pan/internal/provider/pikpak/transfer_test.go` |
| 新增 | `pan/internal/provider/torrent/smart.go` |
| 新增 | `pan/internal/provider/torrent/smart_test.go` |
| 新增 | `pan/internal/share/pikpak_test.go` |
| 新增 | `tools/build_macos.sh` |
| 新增 | `tools/install_macos.py` |
| 新增 | `使用说明-macOS.md` |
