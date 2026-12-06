# Nexus 外设电量中心

[下载 Nexus v74.6 完整安装包](https://github.com/1245047209-dotcom/1/releases/download/v74.6/Nexus-v74.6-Windows-x64-Setup.exe) · [发布记录及校验文件](https://github.com/1245047209-dotcom/1/releases/tag/v74.6)

Nexus v74.6 是 Windows x64 桌面外设电量工具，完整安装包内置 Python/Tk、Go 后端、WPF 与 React / WebView2 界面，以及固定版 WebView2 运行环境。安装时无需另外下载运行库。

已安装的旧版可在软件内检查更新，下载完整安装包并校验 SHA-256 后覆盖升级。设备列表、设置、用电记录、更新偏好和开机启动的启用或禁用状态均予以保留。

## 源代码与构建

[v74.6 完整源码](sources/v74.6/) · [源码构建说明](sources/v74.6/README.md) · [源码校验清单](sources/v74.6/SOURCE_MANIFEST.json)

`sources/v74.6/` 保存本版 Python、Go、WPF 和 React / WebView2 源码。`release-full/` 保存完整安装包构建、旧版覆盖升级、公开下载与安装验证脚本。`app/` 保留前一版 Go/WPF 架构源码。

发布流程验证单元测试、运行环境、真实 WebView 前端加载、v73.9 与 v74.5 覆盖安装和禁用自启状态保留；旧更新器通过公开下载和安装验证后，才将正式版设为最新。
