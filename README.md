# Nexus 外设电量中心

## 最新源码 v74.6

[浏览完整源码](sources/v74.6/) · [构建说明](sources/v74.6/README.md) · [文件校验清单](sources/v74.6/SOURCE_MANIFEST.json)

v74.6 为本次上传的完整源码快照，包含 Python、Go、WPF 和 React / WebView2 前端。源码已排除本机数据和构建缓存。本次更新不包含 v74.6 安装包；以下下载链接仍指向最新正式安装版。

[下载最新正式版](https://github.com/1245047209-dotcom/1/releases/latest)

Nexus v74.5 是 Windows x64 桌面外设电量工具。Go 后端处理设备读数、托盘、续航记录、设置与软件更新，界面使用 C# WPF。

发布附件包含 Windows 安装包、完整源码 ZIP，以及各自的 SHA-256 校验文件。覆盖安装保留设备列表、设置和耗电记录。

## 源代码与构建

`app/go_backend/` 保存 Go 后端及测试，`app/native/` 保存 WPF 源码。完整源码可从 Releases 下载。

Windows 发布工作流验证 Go 测试、主窗口和托盘启动、安装文件哈希，以及从上一版覆盖安装时的用户数据与开机自启状态。开发与发布方法见 [PUBLISHING.md](PUBLISHING.md)。
