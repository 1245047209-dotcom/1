# Nexus 版本发布

1. 修改 `app/` 中的 Go 后端或 WPF 源码，并同步更新 `app/VERSION`、`release-input/release.json` 和 `release-input/notes.md`。
2. 核对基线安装包和 Inno Setup 编译器的 SHA-256。基线安装包用于重建图片资源和执行覆盖安装检查。
3. 提交到 `main`。Windows 工作流构建 Go 后端和 WPF 界面，并验证源码、安装包、快捷方式和覆盖安装行为。
4. 工作流生成安装包、完整源码 ZIP 和校验文件，然后发布带齐附件的正式版。

构建脚本使用 Python 生成清单、打包并运行部署检查。应用运行由 Go 后端和 WPF 界面完成。
