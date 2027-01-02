# Emoji Delivery（表情包速递）

一款轻量、原生、低内存占用的 Windows 表情包管理与极速贴图工具，基于 Go 与 [NSGo](https://github.com/nsgo-dev/nsgo) 构建。支持全局热键唤起无焦点悬浮抽屉、单击自动粘贴至当前聊天框、本地 QQ / 微信表情一键导入与智能体积压制。

## 核心特性

- **无焦点悬浮速递抽屉 (`Alt + E`)**：任意聊天窗口（微信、QQ、飞书、Discord、浏览器等）按快捷键即在鼠标旁弹出，不抢占输入法与聊天框焦点；单击表情写入文件剪贴板（保留 GIF 动图）并自动发送 `Ctrl+V` 粘贴。
- **QQ / 微信本地表情导入**：自动识别本机微信 3.x / 4.x（支持 V0 XOR 与 V1 AES `.dat` 自动解密）及 NTQQ / 旧版 QQ 收藏表情目录（自动修复动图错误后缀），支持流式并行去重入库。
- **智能 GIF / 静态图压制引擎**：
  - 内置「微信 ≤950 KB」「极速 ≤2 MB」「高清 ≤4 MB」与自定义压制参数。
  - 自适应 RGB555 直方图 Median-Cut 调色板量化、帧间透明差分与脏矩形裁剪，严守微信 1 MB 红线。
  - 支持单张原图对比滑块与精细调参重压。
- **轻量常驻与虚拟化渲染**：
  - 主画廊与悬浮抽屉均采用 `core.List` 视口懒加载虚拟化，千枚表情仅挂载可见区域卡片。
  - 抽屉收起与主窗口最小化到任务栏时自动卸载图集与动图解码器并释放堆内存。
  - 支持系统托盘常驻、深浅镀金主题自动跟随系统。

## 下载使用

前往 [Releases](https://github.com/Raing5Days/Emoji_Delivery/releases) 下载最新版本（如 `v0.4.3`）：

1. 解压 `Emoji-Delivery-0.4.3-windows-x64.zip`（或直接运行便携版 `.exe`）。
2. 在任意聊天窗口按 `Alt + E` 呼出悬浮抽屉，支持按 **常用优先 (LRU)**、**最新加入（时间逆序）**、**最早加入（时间正序）** 排序，单击表情即可自动粘贴发送。
3. 日常直接将图片 / GIF 拖入窗口即可自动压缩入库；低频批量导入可通过顶部「+ 导入表情 ▾」二级菜单选择本地文件或一键从 QQ / 微信扫描导入。

## 从源码构建

需要 Go 1.24+（本仓库使用 `go.mod` 中声明的 `nsgo` 工具链）：

```bash
# 运行全部单元测试
go test -v ./...

# 运行性能基准测试
go test -run '^$' -bench '.' -benchmem ./pkg/compress ./pkg/library ./pkg/imimport

# 构建 Windows x64 发行包
go tool nsgo build -target windows_x64 -skip-installers windows
```

## 项目结构

```text
.
├── main.go               # 应用状态、系统托盘、全局热键与投递流程
├── studio.go             # 主管理工作台、虚拟化画廊、详情压制面板与设置弹窗
├── drawer.go             # 无焦点悬浮速递抽屉
├── im_import.go          # QQ / 微信本地表情扫描与流式导入弹窗
├── theme.go              # 浅色 / 深色镀金外观 Token 与主题定义
├── tray_icon.go          # 矢量品牌图标与托盘图标光栅化
└── pkg/
    ├── compress/         # GIF / PNG-8 / JPEG 压缩管线与 RGB555 直方图量化器
    ├── imimport/         # 微信 .dat 解密、NTQQ 后缀修复与目录探测
    ├── library/          # O(1) 索引本地表情库、流式并行入库与预计算检索
    └── winpaste/         # Windows SendInput 快速粘贴与外部目标窗口焦点恢复
```

## 开源协议

基于 [MIT License](LICENSE) 开源。
