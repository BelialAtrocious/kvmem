# KVMem Manager 1.3

管理器显示启动配置、监控、后台日志和关于，聊天入口已移除。窗口边框和页面跟随系统外观。
托盘缩至后台时使用旧版 Manager 的黑色 Strata 图标；EXE 文件、窗口、任务栏和 Alt-Tab 也统一使用同一黑色图标。

## 温度与采样

温度、Top P、Top K 和随机种子通过 PolyStrata 的 `/settings` 保存。
运行中修改对后续请求生效；停止后修改则在下次加载模型时生效。
留空删除相应覆盖值，恢复引擎默认值。当前 PolyStrata 持久设置接口不支持
Min P 和重复／存在／频率惩罚，这些输入禁用并注明原因。

设置按主模型完整路径分开保存：
`%LOCALAPPDATA%\KVMem\manager\<模型路径摘要>\strata-kvmem.shared-settings.json`。
启动配置使用同目录的 `strata-kvmem.json`，避免旧包装器每次在临时目录创建配置导致采样丢失。
上下文、输出上限、思考预算等继续使用后端原有设置。

## 自动匹配草稿

选择或切换主模型时，先清除上一个模型的草稿路径，然后检查主模型所在目录。
按模型家族匹配 dSpark／DFlash 文件，忽略量化后缀、GSQ/RCO/UD 标记和分片编号。
例如 Inkling 2 Mini 会匹配 `dspark-Inkling-2-Mini-Q8_0.gguf`，不会匹配给 Qwen。
找不到则保持路径为空；Qwen 的内置 MTP 不需要外部草稿。
匹配到受当前引擎支持的草稿后，会选择相应推测模式。多个匹配中优先保留有效手动选择。
仅搜索当前模型目录，不跨模型目录复用路径。异步返回时会检查模型是否已改变，防止快速切换写回旧结果。

## 安装和构建

先停止模型和本地控制台，用安装包的 Python 安装扩展。下面以当前安装目录 `C:\kvmem-v0.20.poly2` 为例，其他版本请替换为实际路径：

```bat
C:\kvmem-v0.20.poly2\runtime\python\python.exe integration\install_backend.py C:\kvmem-v0.20.poly2
build.cmd
```

后端原始文件保存为 `.before-manager`。安装器检测源码锚点，可重复运行；不匹配的版本会报错。
构建使用 Go 1.25+ 和固定版本的资源编译工具 `github.com/akavel/rsrc@v0.10.2`，
将 `assets/kvmem.ico` 嵌入 EXE，不需要 C 编译器。首次构建需要下载该构建工具。
输出 `out/KVMem-Manager.exe`。现有安装位置保存在 `%LOCALAPPDATA%\KVMemDesktop\settings.json`。

## OpenCode V2

后端启动后运行：

```bat
C:\kvmem-v0.20.poly2\runtime\python\python.exe integration\install_opencode.py
```

此脚本备份全局 `opencode.json`，添加 `kvmem/local` 和
`~/.config/opencode/plugins/kvmem-backend/index.ts`；保留其他供应商和默认模型。
在 OpenCode 模型选择器中选择 KVMem，思考档位来自后端模型模板。
插件每五秒以及请求解析前读取后端状态，同步模型 ID、API 地址、上下文、输出上限和思考档位。
未单独限制输出时，上下文作为能力上界；请求中不发送客户端输出上限。
温度、采样、输出上限、思考预算、停止词和模板开关等客户端覆盖项在发送前移除，
只保留选定的 `reasoning_effort`。没有选择档位时继承后端默认思考强度。
后端没启动时保留最后一次已知模型信息，新请求由后端连接状态决定。

## 验证

```bat
go test ./...
C:\kvmem-v0.20.poly2\runtime\python\python.exe -m unittest discover -s integration -p "test_*.py" -v
out\KVMem-Manager.exe --self-test
C:\kvmem-v0.20.poly2\runtime\python\python.exe integration\smoke_api.py
```

`smoke_api.py` 针对本机端口 18200 的 Inkling 测试实例，检查流式输出、思考档位和工具调用。
该脚本为每个测试请求指定有限输出长度，不更改后端采样默认值。

## 图标来源

`assets/kvmem.ico` 是黑色 Strata 的多尺寸图标（16–256 px），带浅色圆角底，
用于 EXE 文件图标和文件夹快捷方式，避免深色桌面下黑色标志看不清。
窗口（任务栏、Alt-Tab、预览）和托盘使用同一份内嵌图标；旧安装包缺少资源时回退到 `ui/dist/favicon.ico`。
`assets/manager-plate.svg` 是带底框的图标源文件，`assets/manager-original.svg` 保留无底框原图。
`assets/llama-original.ico` 保留原 llama.cpp 图标备用。

## 工具截图兼容

OpenCode 有时会把工具截图作为单独的、没有文字的 user 消息发送。
KVMem 的检索 Query 需要文字。插件为启用视觉的后端补充同消息的检查说明；
关闭视觉时，把不可用的图像替换为明确的缺失说明，让对话继续且不声称已检查像素。
实际看图需启用视觉、指定同模型的 mmproj 与可用的视觉 worker。
