# 链接解析下载器 2.7.0 · macOS

在 Apple 芯片的 Mac 上打开安装映像，把「链接解析下载器」拖到「应用程序」。打开软件后粘贴分享链接，选清晰度或文件，再点击下载。安装包面向 macOS 15 及以上，并在 macOS 26.5.1 上验证。

下载默认保存在「下载 → 链接解析下载器」，可以在软件设置里修改。设置、历史和登录信息放在 `~/Library/Application Support/VideoDownloader`。需要网页登录时，软件会用本机的 Chrome 或 Edge 打开独立的登录窗口。登录后回到软件点「完成」，登录信息会加密保存在本机。Telegram 从公开源码构建，首次使用需在软件里填写自己的 API ID 和 API Hash。

默认跟随 macOS 的代理设置。如果小红书、抖音或快手出现连接失败，可在「设置 → 网络与登录」开启「国内分享链接直连」，再重新解析。这个选项默认关闭，只影响这三个平台的解析和下载，不修改 Mac 的网络设置。如果在应用内手动填写了代理，应用将优先使用手动设置。

## PikPak 分享下载

在解析页粘贴 `https://mypikpak.com/s/…` 或 `https://mypikpak.net/s/…`，可连同提取码一起粘贴。只有一个根文件夹时，解析页会自动展开第一层。双击子文件夹或点左侧箭头可继续展开。搜索框只查找已加载的条目。含文件夹的分享默认不勾选，选好文件和保存位置后点「下载」。如果某一层显示「暂无可见内容」，表示 PikPak 没有返回可显示的条目。再次打开历史记录时，受保护的分享需要重新输入提取码。未完成下载任务的提取码会用本机密钥加密保存。

默认只下载公开原文件，不会自动切换画质。需要临时转存时，进入「设置 → 网络与登录 → 网盘账号」，选择 Google 登录并在浏览器确认授权，打开「PikPak 自动临时转存」，再重试受限任务。登录信息加密保存在本机，重启后继续使用。临近过期时自动续登，主动退出或授权失效后需重新授权。

仅对直下受限且具有原文件指纹的任务转存。下载前核对网盘容量、账号和副本编号，续传复用同一副本。完成后校验大小及 GCID，在正式路径复核，最后仅将本次创建的副本移入回收站。回收站仍可能占用空间。暂停、取消、校验失败、关闭开关或退出登录可能保留副本，请在官网核对。转存结果不明确时不会重复提交。下载器不会清空回收站。

遇到地区限制时，可逐层展开公开网页提供的目录，各层只显示网页的第一页，下载按钮会停用。

### 原画直下与 416

软件优先检查原文件下载链接，随后检查公开的原画地址。下载大文件前会检查中间偏后位置的可读性。分段请求被拒绝时，再验证普通整文件请求是否返回完整文件。若支持整文件下载，软件可以改用单连接。仅提供片段时会提示「直下受限」，停止重复下载并保留已下载部分。点重试图标可重新检测同一分享。不要删除仍需保留的任务或 .pandl 临时文件。

当公开分享只提供预览或没有原文件直链时，下载器会根据 PikPak 返回的来源编号核对同一文件，最多追溯三层。来源必须公开，文件编号、大小和文件指纹都要匹配。来源未公开、需要提取码或文件不一致时会停止。含提取码的任务只检查当前分享。重新检测时会重新核对来源。来源查询思路参考 [PIKPAK-Down](https://github.com/KanoTis/PIKPAK-Down)。

分享接口参考 [Gopeed PikPak 扩展](https://github.com/TeamBreakerr/gopeed-extension-pikpak) 和 [AList 的 PikPak 分享驱动](https://github.com/AlistGo/alist/tree/main/drivers/pikpak_share)。

## 源码与构建

Mac 版使用 LinkDownloader v2.7.0 的桌面和网盘引擎源码。原作者为 MoyerZhang-Claude，许可证见 `LICENSE`。 [原项目源码](https://github.com/MoyerZhang-Claude/link-downloader/tree/67fe15088655ec07648a2180d9f53d304fbf51e6) [v2.7.0 发布页](https://github.com/MoyerZhang-Claude/link-downloader/releases/tag/v2.7.0)

在 Apple 芯片 Mac 的 Python 3.12 虚拟环境安装 `requirements.txt`，准备 Go 1.27 和适用于 arm64 的 FFmpeg、FFprobe、Deno。将 `LINKDOWNLOADER_MEDIA_DIR` 指向这三个可执行文件所在目录，再运行 `tools/build_macos.sh`。Mac 构建使用 PySide6 6.11.3，解析内核使用 v2.7.0 指定的版本。

应用内置 FFmpeg 9.1、FFprobe 9.1 和 Deno 2.7.6。 [FFmpeg 与 FFprobe 二进制](https://ffmpeg.martin-riedl.de/) [FFmpeg 源码](https://ffmpeg.org/download.html) [Deno 二进制](https://www.npmjs.com/package/@deno/darwin-arm64/v/2.7.6) [Deno 源码和许可](https://github.com/denoland/deno/tree/v2.7.6)

## BT 智能加速

在「设置 → 下载 → BT 下载」中开启。默认关闭。仅为本应用的 BT 对等节点增加一条 TCP 连接路径。软件会保留直连、DHT、Tracker 和原有的 uTP，因此该功能无法隐藏你的 IP。不会修改系统代理、TUN 或代理客户端所选的线路。

本机 SOCKS5 默认使用 127.0.0.1 的 33210 端口。仅使用允许 BT 的线路。若客户端提供多个独立端口，可填入最多四个端口并用逗号分开。引擎对新连接比较直连与代理的连接建立速度，按各端口近期接收流量和活跃连接数优选，并定期抽样其他端口。只有一个端口时使用该端口当前线路，无法自动切换客户端内部的地区。关闭约两秒后断开代理连接。暂停后继续可重新寻找节点。实际速度取决于种子活跃度和对端上传能力。
