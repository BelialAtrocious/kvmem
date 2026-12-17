# KVMem 原生桌面客户端

本目录已继续开发为 **KVMem Manager 1.3**：移除聊天页，加入后端持久采样、
自动 dSpark／DFlash 匹配、OpenCode V2 接入和旧版黑色 Strata 程序／任务栏／托盘图标（浅色圆角底，深色模式可见）。
当前安装、构建和使用说明见 [管理器说明](docs/MANAGER.zh-CN.md)。以下保留原版客户端文档供参考。

为 KVMem 控制台做的 Windows 原生外壳：一个 exe，不再单独开浏览器窗口。标题栏与右侧指标列用 GDI 自绘；
聊天和启动配置直接使用**控制台自带的网页界面**，只在对应标签打开时才存在一个内嵌 WebView2 视图，离开即销毁。

![聊天页](docs/panel.png)

## 功能

- **两个标签页，靠右排列**：
  - **聊天**：嵌入控制台**自带的聊天模块**；控制台页面自带的头栏（品牌/导航/外观选择）被隐藏，
    聊天铺满标签页，右侧仍是原生指标列（服务、显卡、tok/s、上下文、CPU/RAM、最近请求）。
  - **控制台**：控制台的启动器页面 `/monitor/#config`（启动配置 / 监控 / 后台日志 / 关于）；
    这里的聊天入口被隐藏——聊天只在「聊天」标签里。
- **不打开外部浏览器**：页面在窗口内运行；离开标签即销毁 WebView2 环境并释放内存。`F5` 重建当前视图
  （关闭并重新创建环境），页面卡死也能恢复。
- **先出窗口**：窗口约 0.2 秒出现；控制台在后台连接/启动，启动中与失败状态都显示在界面里，可重试。
- **桌面行为**：单实例、最小化到任务栏、关闭进托盘、托盘菜单（显示 / 启动上次配置 / 关闭服务 / 数据目录 / 退出）。
- **隐藏时很小**：最小化或收进托盘时工作集约 4 MB。

## 运行要求

| | |
|---|---|
| 系统 | Windows 10 1809+ 或 Windows 11，x64 |
| 运行时 | [Microsoft Edge WebView2 运行时](https://developer.microsoft.com/microsoft-edge/webview2/)（Win11 自带） |
| KVMem | 已安装的 KVMem 包（含打包好的 UI 与控制台） |
| 构建 | Go 1.25+，`CGO_ENABLED=0`（不需要 C 工具链，无第三方 Go 依赖） |

## 快速开始

1. 构建或下载 `KVMem-Manager.exe`。
2. 放到 **KVMem 安装包根目录**，与 `START-HERE-CN.bat` / `START-HERE-EN.bat` 同级
   （客户端会查找 `scripts/local-console.py`、`runtime/python/python.exe`、`ui/monitor/index.html`、`ui/dist/index.html`）。
3. 双击运行：会复用该安装正在运行的控制台，没有就自己拉起一个。

原来的网页启动器照常可用，两套前端并存。

## 构建与测试

```bat
build.cmd                         :: 产出 out\KVMem-Manager.exe（windowsgui、裁剪符号）
go test ./...                     :: 接口解码与端口工具
out\KVMem-Manager.exe --self-test         :: 结构体布局、窗口、布局几何、WebView2、托盘
out\KVMem-Manager.exe --render-shot a.png :: 导出一帧原生界面
out\KVMem-Manager.exe --smoke             :: 显示 → 最小化 → 还原 → 收托盘 → 退出
out\KVMem-Manager.exe --web-test a.png --console-url http://127.0.0.1:18500
                                  :: 控制台标签 + F5 重建（配合 testdata/fakeconsole）
out\KVMem-Manager.exe --page console      :: 直接以控制台标签启动（截图/测试）
out\KVMem-Manager.exe --version
```

`testdata/fakeconsole` 是测试用假控制台（状态、快照、日志、最小 `/monitor/` 页面与 `/chat/view/`），
不需要模型就能跑通界面。

## 与 KVMem 的接口

| 接口 | 用途 |
|---|---|
| `GET /api/launcher/info` | 连接、能力、已保存草稿、后端、GPU |
| `GET /api/launcher/status` | 服务状态、模型、端口、实例（指标列与托盘提示） |
| `GET /api/monitor/snapshot` | GPU/CPU/内存、吞吐、上下文、最近请求 |
| `POST /api/launcher/{save,preview,start,stop}` | 草稿与服务控制 |

聊天、启动配置、日志都由控制台自己的页面在嵌入视图里完成，不存在第二份实现需要同步。
响应容错解码（指针字段、忽略未知字段、数字允许是字符串）。

## 数据文件

| 文件 | 用途 |
|---|---|
| `%LOCALAPPDATA%\KVMemDesktop\settings.json` | 窗口位置、端口、行为开关 |
| `%LOCALAPPDATA%\KVMemDesktop\console.log` | 控制台输出 |
| `%LOCALAPPDATA%\KVMemDesktop\panel.log` | 客户端日志 |
| `%LOCALAPPDATA%\KVMemDesktop\WebView2\` | 内嵌页面数据（仅标签打开时） |

## 限制

- 仅 Windows（Win32 + WebView2），没有 macOS/Linux 版本。
- 两个标签都依赖 WebView2 运行时（聊天就是控制台的网页界面）。
- 原生指标列与控制台的监控页会显示重叠的数据；指标列是为了聊天时也能看到数字。

## 实现笔记

`reference/NOTES.md` 记录了容易踩坑的部分：无边框窗口（`WM_NCCALCSIZE` / `WM_GETMINMAXINFO` / `WM_NCHITTEST`）、
内存回收顺序（`GC → FreeOSMemory → SetProcessWorkingSetSize`）、单实例互斥量、WebView2 的内部导出与借用引用、
控制台连接状态机，以及聊天标签如何切到控制台自带的聊天视图。

## 许可证

Apache License 2.0，见 [LICENSE](LICENSE)。不链接任何第三方 Go 模块，也不附带 WebView2 loader DLL。
