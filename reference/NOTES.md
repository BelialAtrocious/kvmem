# 实现笔记

一个 exe 的 Windows 原生外壳：自绘标题栏与右侧指标列，聊天/配置页面用控制台自带的网页，内嵌 WebView2 按需创建、离开即销毁。

```
kvmem-native-desktop\
├─ cmd\kvmem\        main.go（窗口/消息/启动顺序/页面）· titlebar.go（自绘标题栏 + 两个标签）
│                    paint.go（指标列/页面状态）· children.go（布局与鼠标）· webSurface.go（内嵌页面生命周期）
│                    state.go（1 Hz 轮询）· tray.go · chrome.go（无边框窗口）· gdi.go
│                    single.go（单实例）· selftest.go（自检/截图/冒烟脚本）
├─ internal\kvapi\   唯一允许出现控制台 URL 与字段名的适配层（含单测）
├─ internal\kvhost\  设置、包发现、控制台进程、Win32 基础封装
├─ internal\webhost\ WebView2 宿主（URL 无关，不依赖 KVMem）
└─ testdata\fakeconsole\  测试用假控制台（不进交付物）
```

## 1. 启动顺序：先窗口，再控制台

```
单实例 → 设置/包发现 → 建类/窗口 → 托盘 → showWindow()
→ startPolling()（未连接时显示「未连接」）
→ ensureConsole()  // 异步：goroutine 里做 FindConsole/StartConsole/WaitConsole
→ 消息循环
```

- 连接器绝不在 UI 线程等待；结果通过 `PostMessage(wmAppConsole)` 交回。
- `api / draft / port` 由 `apiMu` 保护，UI 线程用 `client()` / `consolePort()` / `draftConfig()` 取值。
- 状态机 `idle → starting → ready | failed`；就绪后 `web.open(a, a.pageURL())` 打开当前标签页。
- 退出时 `quitting` 置真，`WaitConsole` 的 `exited` 回调据此放弃等待。
- 测试路径（`--smoke` 等）用同步连接 `connectConsoleSync()`，时序确定。

## 2. 接口层：只依赖原生 API

`internal/kvapi` 是唯一知道控制台 HTTP 的地方（`rg '/api/' cmd/` 应无命中）：`Info/Status/Snapshot/Logs/Save/Preview/Start/Stop`、
`FindConsole/WaitConsole/PickPort/PortFree`。响应全部指针字段 + 未知字段忽略；`Number` 同时接受数字与数字字符串
（真实控制台的 `gpus[].memory_mib` 是字符串）；错误归一成 `kvapi.Error{Kind,Status,Message}`。

聊天、启动配置、日志不经过客户端：它们由控制台自己的页面在嵌入视图里完成，客户端只提供原生指标列与服务控制。

## 3. 内嵌页面（webSurface）

- 两个标签共用一个 `webSurface`，`kind` 区分页面；页面切换或 F5 时**先 teardown 再 setup**：
  `Controller.Close()` → `Environment.Release()` → 销毁容器 → `GC + FreeOSMemory + trim`。
- 聊天标签：打开 `/monitor/`，等 `document.documentElement.dataset.shellReady === 'true'` 后由页面脚本
  **隐藏控制台头栏**（`.s-header{display:none}`）并点击 `[data-page="chat"]`，显示的就是控制台自带的聊天模块。
- 控制台标签：打开 `/monitor/#config`，并注入 `.s-nav [data-page="chat"],[data-chat-link]{display:none}`
  隐藏页面里的聊天入口（聊天只在「聊天」标签里）。
- 不要再依赖 `/chat/` 或 `/chat/view/` 直接当页面：前者资源按 `/monitor/` 绝对路径引用、后者缺少 shell 的主题/布局。
- WebView2 三个关键点：入口是运行时自带 `EmbeddedBrowserWebView.dll` 的内部导出
  `CreateWebViewEnvironmentWithOptionsInternal`；完成回调拿到的是**借来的引用**，必须立刻 `AddRef`；
  创建/销毁都在 UI 线程用 `PostMessage` 驱动。
- 容器是 `STATIC` 子窗口，尺寸随 `WM_SIZE` / `WM_DPICHANGED` 重排，并 `NotifyParentWindowPositionChanged`。

## 4. 布局

- 聊天页三栏：`网页（控制台聊天） | 右侧原生指标列 200`（1024 以下 168）。
- 控制台页：网页占满标题栏以下区域。
- 标题栏：品牌 + 状态点 + 模型名在左，动作工具条（启动上次配置/停止服务/退出）居中，两个标签靠右（窗口按钮之前）。

## 5. 无边框窗口

- `WM_NCCALCSIZE` 返回 0（最大化时按 `SM_CXSIZEFRAME + SM_CXPADDEDBORDER` 内缩）；`WM_GETMINMAXINFO` 用显示器工作区修正；
  `WM_NCHITTEST` 6 px 边缘 + 标题栏 `HTCAPTION`。
- 最小化 = 普通任务栏最小化；关闭 = 收进托盘；退出是显式动作（按钮/托盘菜单）。

## 6. 内存回收顺序很关键

不可见（最小化/托盘/关闭页面）时：

```go
stopPolling()
runtime.GC()
debug.FreeOSMemory()
trimWorkingSet()   // SetProcessWorkingSetSize(-1,-1)，必须最后一步
```

先 trim 再 GC 会把换出的页又读回来（实测 100 MB+）。顺序正确后：聊天页显示约 37 MB 工作集、最小化/托盘约 4 MB
（WebView2 的渲染进程另算，关闭页面即退出）。

## 7. 数据流

- UI 线程：窗口、GDI、WebView2 调用。
- 轮询 goroutine：1 Hz 取 status + snapshot，写快照后 `PostMessage(wmAppState)`，驱动指标列与托盘提示。
- 控制台连接器 goroutine：进程/HTTP 探测 → `PostMessage(wmAppConsole)`。

## 8. 测试工具（同一 exe，正常使用不触发）

| 开关 | 用途 |
|---|---|
| `--self-test` | 结构体尺寸、窗口类、布局几何、WebView2 运行时与环境、托盘 |
| `--render-shot a.png` | 导出原生界面的一帧（不含 WebView2 内容） |
| `--smoke` | 显示 → 最小化任务栏 → 还原 → 关到托盘 → 退出 |
| `--web-test a.png` | 控制台标签：打开 → 记录标题 → F5 重建 → 截图 → 切回聊天（配合 `testdata/fakeconsole`） |
| `--page console` | 启动即停在控制台标签（截图/测试用） |
| `--console-url` / `--allow-multiple` | 指向假控制台 / 绕过单实例（仅测试） |

注意：`PrintWindow` 截不到 WebView2 的合成内容，截图请用屏幕抓取（`CopyFromScreen`）或让页面自己渲染。
`go test ./internal/kvapi` 覆盖容错解码（full/minimal/extra）、错误信封与端口选择。
