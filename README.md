# Nexus 外设电量中心

[下载 Nexus v74.7 完整安装包](https://github.com/1245047209-dotcom/1/releases/download/v74.7/Nexus-v74.7-Windows-x64-Setup.exe) · [发布记录及校验文件](https://github.com/1245047209-dotcom/1/releases/tag/v74.7)

Nexus v74.7 是 Windows x64 桌面外设电量工具，完整应用安装包包含 Python/Tk、Go 后端、WPF 与 React / WebView2 界面。安装器复用系统已有的 WebView2，缺失时才通过微软官方引导器联网补装。

旧版可在软件内检查更新，下载完整应用包并校验 SHA-256 后覆盖升级。设备列表、设置、用电记录、更新偏好和开机启动的启用或禁用状态均予以保留。从 v74.6 升级时会在确认共享运行库可用后清理旧的内置浏览器，释放安装空间。

## 源代码与构建

[v74.7 完整源码](sources/v74.7/) · [源码构建说明](sources/v74.7/README.md) · [源码校验清单](sources/v74.7/SOURCE_MANIFEST.json)

`sources/v74.7/` 保存本版 Python、Go、WPF 和 React / WebView2 源码。`release-full/` 保存构建、运行库检测、旧版升级和公开下载验证脚本。前一版完整离线包及源码保留在 v74.6 发布记录中。

发布流程验证单元测试、真实系统 WebView2 前端加载、v73.9/v74.5/v74.6 覆盖安装、用户数据及禁用自启状态保留。旧更新器通过公开下载和安装验证后，才将正式版设为最新。
