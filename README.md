<div align="center">

<img src="build/appicon.png" alt="claude-check logo" width="96" height="96" />

# claude-check

**跨平台网络环境、代理泄露与浏览器指纹检测修复工具**

基于 **Go + Wails v2** 构建，一键检测出口 IP 类型、DNS 泄露、时区偏差、语言排序、WebRTC 与 Canvas/WebGL 指纹，给出综合风险评分；对不合格项提供一键修改（支持 **Clash Verge Rev**、**v2rayN** 与 **Chrome / Edge / Safari** 同步联动）与修改前配置快照无损恢复。

![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat-square&logo=go&logoColor=white)
![Wails](https://img.shields.io/badge/Wails-v2.17.1-DF0000?style=flat-square)
![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS-1f2937?style=flat-square)
![CI](https://img.shields.io/badge/GitHub%20Actions-Auto%20Build-2088FF?style=flat-square&logo=github-actions&logoColor=white)

</div>

---

## 界面预览

![界面功能预览](docs/preview.png)

1. **左侧评分与出口概览**：270° 仪表盘展示综合环境评分（满分 100 分），下方同步显示当前出口 IP、归属位置、ASN 以及检测到的系统代理端口。
2. **右侧 6 项核心检测表**：展示每项的当前状态、风险等级（低 / 中 / 高）及具体原因，点击任意行可展开详细参数对照。
3. **按需修改按钮**：合格项显示 `合格` 无需操作；存在风险且支持本机修复的项目（DNS、时区、语言）自动出现修改入口。
4. **快照备份与一键恢复**：首次修改前自动记录原始配置，左侧显示已备份项目及时间，支持单项恢复或全局 **「一键恢复」**。

---

## 快速开始

前往仓库的 [Releases](https://github.com/tommycyl/claude-check/releases) 或 [Actions](https://github.com/tommycyl/claude-check/actions) 下载对应平台产物：

- **Windows（`claude-check-windows-amd64.exe`）**
  双击运行即可完成检测；如需使用“修改 / 恢复”功能，建议右键选择 **「以管理员身份运行」**，或在普通启动后点击界面提示的 **「以管理员身份重启」**。
- **macOS（`claude-check-macos-universal.dmg`，兼容 Apple Silicon 与 Intel）**
  打开 `.dmg` 将 `claude-check.app` 拖入「应用程序」文件夹。由于未使用 Apple 开发者证书签名，首次打开若系统提示“无法验证开发者”或“已损坏”，在终端执行一次放行命令即可：
  ```bash
  xattr -cr /Applications/claude-check.app
  ```

---

## 本地开发

### 环境要求
- **Go** `1.26+`
- **Node.js** `22+` 与 **npm**
- **Wails CLI** `v2.17.1`：
  ```bash
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1
  ```
- Windows 需系统内置 **WebView2 Runtime**（Windows 10/11 通常已自带）；macOS 需安装 Xcode Command Line Tools。

### 常用命令

```bash
# 克隆仓库
git clone https://github.com/tommycyl/claude-check.git
cd claude-check

# 启动带热重载的开发模式
wails dev

# 运行全部单元测试
go test -v ./...

# 打包构建可执行文件（Windows 输出至 build/bin/claude-check.exe）
wails build -clean
```

---

## 感谢支持

如果这个小工具对你有帮助，欢迎点一个 **Star** ⭐ 支持一下！  
使用过程中遇到问题或有适配新代理客户端的建议，也欢迎随时提交 [Issue](https://github.com/tommycyl/claude-check/issues) 或 Pull Request。

