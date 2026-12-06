# Nexus 完整安装包发布

v74.6 的应用源码位于 `sources/v74.6/`，安装包构建与验证脚本位于 `release-full/`。`app/` 和 `scripts/` 保留前一版 Go/WPF 架构及其构建脚本。

GitHub Actions 的 `Publish Nexus full installer` 工作流会：

1. 校验源码清单，运行 Python、Go 和前端检查。
2. 编译 Go、WPF、WebView2 宿主及 React 前端，打包 Python/Tk 和经过 SHA-256、微软签名验证的固定版 WebView2。
3. 构建完整 `Setup.exe`、源码 ZIP 和 SHA-256 校验文件，检查安装包不超过旧更新器的 512 MiB 上限。
4. 在独立 Windows runner 上验证 v73.9、v74.5 覆盖安装、用户数据及禁用自启状态保留，并实际加载打包的 WebView2/React 界面。
5. 上传候选发布，由旧版更新器公开下载、校验并安装完整包；通过后才设置为最新正式版。

安装包沿用原 AppId 和默认安装目录，用户状态文件不进入安装包。开机启动迁移只更新已有的本安装目录快捷方式，并保留 Windows 的启用或禁用记录。

源码清单记录精确文件字节，`.gitattributes` 禁止对本版源码自动转换换行符。修改源码后必须重建 `SOURCE_MANIFEST.json`。已发布版本不可覆盖；后续版本需同步更新源码目录、版本声明、发布元数据及工作流中的版本引用。
