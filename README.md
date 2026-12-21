# 链接解析下载器 · macOS 版

基于 [MoyerZhang-Claude](https://github.com/MoyerZhang-Claude) 开发的 [链接解析下载器 v2.7.0](https://github.com/MoyerZhang-Claude/link-downloader/tree/67fe15088655ec07648a2180d9f53d304fbf51e6)，由 [@1171319393-rgb](https://github.com/1171319393-rgb) 独立维护 macOS 适配版。适用于搭载 Apple 芯片、运行 macOS 15 及以上版本的 Mac。

原版已有视频与图文解析、B 站批量下载、网盘分享、Telegram、磁力链接和种子下载等功能。本仓库保留桌面端、Go 下载引擎及相关测试，提供 Mac 版源码和构建脚本。Windows 和 Android 用户可前往[原作者发布页](https://github.com/MoyerZhang-Claude/link-downloader/releases)。

[使用说明](使用说明-macOS.md) · [逐文件改动清单](docs/CHANGES.md) · [上游说明文档](https://github.com/MoyerZhang-Claude/link-downloader/blob/67fe15088655ec07648a2180d9f53d304fbf51e6/README.md)

## Mac 版做了哪些改动

| 方面 | 本版适配与改动 |
| --- | --- |
| 应用打包 | 为 Apple 芯片构建原生架构的 Go 引擎，用 PyInstaller 打包为 .app，随应用加载 FFmpeg、FFprobe 和 Deno。 |
| 系统交互 | 适配 Finder 文件定位、全局快捷键、单实例运行、界面主题和浏览器登录。为下载引擎增加 macOS 文件锁，避免多个进程同时写入任务库。 |
| 本地数据 | 设置和历史记录保存在 Mac 的应用支持目录，使用 macOS 钥匙串保管本地加密密钥。 |
| 网络与下载 | 默认跟随系统代理，可单独让小红书、抖音、快手直连。直链下载默认使用 16 个连接，上限 32 个。为视频片段下载增加本机转发和 HLS 片段完整性检查。 |

## 新增功能

### PikPak 分享

粘贴分享链接和提取码后，可以逐层展开文件夹，搜索已加载的条目并勾选下载。默认只取公开原文件。遇到仅提供预览的分享，会核对公开来源的文件编号、大小和指纹，最多追溯三层。分段请求受限时会检查整文件能否下载，避免把预览片段当成完整文件保存。

直下受限时可以重新检测原文件，也可以登录自己的 PikPak 账号，选择「开启转存并重试」。自动临时转存默认关闭。启用后，续传会复用同一份副本，下载完成并校验大小和 GCID 后，仅将本次新建的副本移入回收站。中断任务可能留下副本，回收站也可能占用容量。

### BT 智能加速

在「设置 → 下载 → BT 下载」中开启。支持最多四个本机 SOCKS5 端口，结合连接建立速度、近期流量和活跃连接数选择路径。直连、DHT、Tracker 和 uTP 仍会工作，**开启后仍可能公开你的 IP**。仅使用允许 BT 的线路，实际速度取决于节点和网络状况。

## 从源码构建

准备 Apple 芯片 Mac、Python 3.12、Go 1.27，以及可执行的 arm64 版 ffmpeg、ffprobe 和 deno。把三个可执行文件放在同一目录，修改下方路径后，在仓库根目录运行。

```bash
python3.12 -m venv .venv
source .venv/bin/activate
python -m pip install -r requirements.txt
export LINKDOWNLOADER_MEDIA_DIR="/path/to/media-tools"
bash tools/build_macos.sh
```

构建结果为 `dist/链接解析下载器.app`。使用 Telegram 功能时需填写自己的 API ID 和 API Hash。软件内的版本检查仍指向上游发布页，本仓库的源码变更请查看 GitHub 提交记录。

## 运行测试

在已安装依赖的虚拟环境中运行。部分测试会启动本机回环服务，Windows 专用的凭据迁移测试在 macOS 上会跳过。

```bash
python tools/test_core_offline.py
python tools/test_app_update.py
go -C pan test -tags nowebtorrent,purego_utp ./internal/share ./internal/provider/pikpak ./internal/provider/torrent
```

## 署名与许可

原作及原版图标、界面归原项目作者所有。Copyright (C) 2026 MoyerZhang-Claude。macOS 适配、下载改进、PikPak 支持和 BT 智能加速由 [@1171319393-rgb](https://github.com/1171319393-rgb) 于 2026 年 12 月完成。本版本独立发布，沿用 [GNU GPL v3.0](LICENSE)，不提供任何担保。请仅下载有权获取的内容。

视频解析使用 [yt-dlp](https://github.com/yt-dlp/yt-dlp)，网盘引擎源自 [PanDL](https://github.com/MoyerZhang-Claude/cloud-drive-link-parsing)。PikPak 分享和来源查询参考 [Gopeed PikPak 扩展](https://github.com/TeamBreakerr/gopeed-extension-pikpak)、[AList](https://github.com/AlistGo/alist/tree/main/drivers/pikpak_share) 和 [PIKPAK-Down](https://github.com/KanoTis/PIKPAK-Down)。[字体许可](app/fonts/OFL.txt)及其他第三方组件的许可各自保留。
