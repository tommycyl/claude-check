<div align="center">

<img src="build/appicon.png" alt="claude-check logo" width="96" height="96" />

# claude-check

**跨平台网络环境、代理泄露与浏览器指纹检测修复工具**

基于 **Go + Wails v2** 构建，一键检测出口 IP 类型、DNS 泄露、时区偏差、语言排序、WebRTC 与 Canvas/WebGL 指纹，给出综合风险评分；对不合格项提供一键修改（含 **Clash Verge Rev** 直改热重载）与修改前配置快照无损恢复。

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

## 核心特性

- **与浏览器同路径探测**：自动读取 Windows 注册表代理或 macOS `scutil --proxy` 代理设置，所有网络探测走与浏览器相同的系统代理链路；WebRTC、Canvas/WebGL 及 JS 时区/语言由内置 WebView 直接采集。
- **不合格才修改，合格零打扰**：只针对有风险且可本机修复的项目提供操作按钮，对出口 IP 线路和正常的硬件指纹仅给出建议，不破坏原有环境。
- **Clash Verge Rev / v2rayN 原生防泄露联动**：
  - **Clash Verge Rev**：自动识别配置目录，将 `dns_config.yaml` 与运行时 `clash-verge.yaml` 的 DNS 覆写设为海外 DoH（`1.1.1.1` / `8.8.8.8` / `9.9.9.9`）+ `fake-ip` + `respect-rules: true`，并通过命名管道（Windows）或 Unix Socket（macOS）实时热重载 Mihomo 内核。
  - **v2rayN**：自动定位正在运行的绿色版或默认配置目录中的 `guiConfigs/guiNConfig.json`，备份后将 `SimpleDNSItem` 的 `RemoteDNS` 设为所选海外 DoH 并开启 `FakeIP`，随后自动重启 `v2rayN` 使配置生效（恢复时同样自动重启还原）。
  - 未检测到上述代理客户端时自动回退到修改系统网卡 DNS。
- **完整快照与无损恢复**：
  - 首次修改某项配置时将原始状态写入用户配置目录下的 `claude-check/backup.json`（权限 `0600`），重复修改不会覆盖原始快照。
  - Windows 修改语言时同步备份并完整还原 `HKCU\Control Panel\International` 区域格式键值（含短日期/长日期/时间格式）及语言列表跟随开关，并发送 `WM_SETTINGCHANGE` 通知系统刷新，避免恢复后日期格式错乱。
  - **Chrome / Edge / Safari 浏览器联动**：修改或恢复**语言**时自动备份并同步更新 Chrome、Edge（`Preferences` 与 `Local State`）及 macOS Safari（`com.apple.Safari`）的首选语言配置；修改或恢复**时区**时自动平滑重启正在运行的 Chrome / Edge / Safari（Chromium 自动带 `--restore-last-session` 恢复标签页），使浏览器 JS 读取到的时区与语言立即同步。
  - 修改前若网卡 DNS 为 DHCP 自动获取，恢复时自动重置为 DHCP。
- **安全权限控制**：Windows 下修改和恢复配置统一校验管理员身份，非管理员点击时弹窗提示并支持一键 **「以管理员身份重启」**；macOS 下通过 `osascript` 原生系统弹窗按需授权。

---

## 检测项与评分体系

总分为各可用检测项得分按权重折算后的 **100 分制**（网络不可达导致无法检测的项目不计入分母）：

| 检测项 | 权重 | 风险判定逻辑 | 是否支持自动修改 | 恢复能力 |
| --- | --- | --- | --- | --- |
| **出口 IP 类型** | 20 | 区分住宅/移动 IP（满分）、已知云厂商/机房 ASN 或代理标记（中风险 10 分）、直连大陆 IP（高风险 0 分） | 不支持（需更换代理线路） | — |
| **DNS 泄露** | 25 | 随机 32 位域名 EDNS 探测：DNS 出口位于国内为高风险（0 分），与出口国家不一致为中风险（12 分），一致为合格（25 分） | 支持（Clash Verge / v2rayN 海外 DoH / 系统网卡 DNS） | 完整恢复原配置文件或网卡 DNS/DHCP |
| **时区** | 20 | 比对系统时区与出口 IP 所在 IANA 时区偏移；一致即合格（20 分），不一致为高风险（0 分） | 支持（切换系统时区、关闭自动时区并重启运行中的 Chrome / Edge / Safari） | 恢复原时区与自动时区开关并同步重启浏览器 |
| **语言** | 15 | 检查系统与 Chrome / Edge / Safari 首选语言与出口 IP 国家期望语言前缀是否一致；一致即合格（15 分），否则中风险（5 分） | 支持（同步调整系统与 Chrome / Edge / Safari 首选语言及区域格式） | 恢复系统与浏览器原语言顺序、区域格式与日期格式 |
| **WebRTC** | 10 | 通过 STUN 检测是否暴露与出口 IP 不同的公网地址 | 不支持（建议开启 TUN 模式或禁用浏览器 WebRTC） | — |
| **Canvas / WebGL 指纹** | 10 | 检查 WebGL 渲染器是否正常（软件渲染或缺失扣分，正常硬件指纹保持不改） | 不支持（正常指纹无需篡改） | — |

---

## 工作原理与跨平台架构

![工作原理与跨平台架构](docs/architecture.png)

### 备份文件位置与安全机制

- **Windows**：`%APPDATA%\claude-check\backup.json`
- **macOS**：`~/Library/Application Support/claude-check/backup.json`
- 只有某一项 **首次修改成功** 后才会保留对应备份；若用户取消授权或写入失败，会自动回滚，不会留下无效备份记录。

---

## 快速开始

### 1. 直接下载运行
前往仓库的 [Releases](https://github.com/tommycyl/claude-check/releases) 或 [Actions](https://github.com/tommycyl/claude-check/actions) 下载对应平台产物：

- **Windows（`claude-check-windows-amd64.exe`）**
  双击运行即可完成检测；如需使用“修改 / 恢复”功能，建议右键选择 **「以管理员身份运行」**，或在普通启动后点击界面提示的 **「以管理员身份重启」**。
- **macOS（`claude-check-macos-universal.dmg`，兼容 Apple Silicon 与 Intel）**
  打开 `.dmg` 将 `claude-check.app` 拖入「应用程序」文件夹。由于未使用 Apple 开发者证书签名，首次打开若系统提示“无法验证开发者”或“已损坏”，在终端执行一次放行命令即可：
  ```bash
  xattr -cr /Applications/claude-check.app
  ```

---

## 本地开发与构建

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
# 运行全部单元测试
go test -v ./...

# 启动带热重载的开发模式
wails dev

# 构建生产版本可执行文件（Windows 输出至 build/bin/claude-check.exe）
wails build -clean
```

---

## 云端自动打包（GitHub Actions）

项目内置了 [.github/workflows/build.yml](.github/workflows/build.yml)，无需本地拥有 Mac 即可通过 GitHub 云端自动编译打包双端产物：

- **手动触发**：在 GitHub 仓库进入 **Actions → Build Desktop App → Run workflow**，等待约 2~5 分钟后，可在任务底部的 **Artifacts** 下载：
  - `claude-check-macos-universal`（内含通用架构 `.dmg`）
  - `claude-check-windows-amd64`（内含 `.exe`）
- **标签自动发布 Release**：推送 `v*` 格式的标签时，会自动编译双端安装包并发布到 GitHub Releases：
  ```bash
  git tag v1.0.0
  git push origin v1.0.0
  ```

---

## 目录结构

```text
claude-check/
├── .github/workflows/build.yml   # GitHub Actions 双端自动编译与 DMG/Release 打包
├── build/                        # 图标资源与各平台打包清单（appicon.png / icon.ico / Info.plist）
├── docs/                         # README 配图资源
├── frontend/                     # 前端界面（HTML / CSS / JS + Wails 自动生成绑定）
├── app.go                        # Wails 暴露给前端的后端方法与管理员权限校验
├── check.go                      # 6 项环境检测、代理请求与综合评分逻辑
├── fix.go                        # 修复编排、backup.json 快照管理与失败回滚
├── tables.go                     # IANA/Windows 时区映射、国家语言与机房 ASN 表
├── clash_verge.go                # Clash Verge Rev 配置识别、DNS 覆写、热重载与还原
├── clash_ipc_windows.go          # Windows 命名管道 Mihomo 控制器通信
├── clash_ipc_darwin.go           # macOS Unix Socket Mihomo 控制器通信
├── v2rayn.go                     # v2rayN 配置解析、DNS 覆写与还原逻辑
├── v2rayn_windows.go             # Windows v2rayN 进程识别与启停管理
├── v2rayn_darwin.go              # macOS v2rayN 进程识别与启停管理
├── browser.go                    # Chrome / Edge / Safari 语言与时区同步备份及还原
├── browser_windows.go            # Windows 浏览器目录识别、启停管理与 WM_TIMECHANGE 广播
├── browser_darwin.go             # macOS Chrome / Edge / Safari 语言与启停管理
├── sys_windows.go                # Windows 系统检测、注册表区域格式与 UAC 提权实现
├── sys_darwin.go                 # macOS 系统检测、osascript 提权与 defaults/networksetup 实现
├── sys_darwin_parse.go           # macOS 命令行输出纯 Go 解析器
├── *_test.go                     # 跨平台与系统逻辑单元测试
├── main.go                       # Wails 应用入口
└── wails.json                    # Wails 项目配置与产品元数据
```

---

## 注意事项

1. **浏览器生效时机**：修改系统**时区**或**语言**后，已打开的 Chrome / Edge 等浏览器窗口不会立即刷新内存中的缓存，需要**完全关闭并重启浏览器**后新窗口才会读取到最新时区；若浏览器内部单独指定过语言排序，也请在浏览器语言设置中同步调整。
2. **其他代理客户端**：当前对 **Clash Verge Rev** 与 **v2rayN** 支持自动修改配置并热重载/重启生效；若使用其他闭源代理客户端，修改系统网卡 DNS 可能不会覆盖客户端内部的远程 DNS 策略，需在对应代理软件中手动开启 TUN + Fake-IP 与海外 DoH 解析。
