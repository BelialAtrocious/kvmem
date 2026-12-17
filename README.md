# KVMem Native Desktop Client

This source now builds **KVMem Manager 1.3**, with backend sampling persistence,
automatic matching of dSpark/DFlash assets, OpenCode V2 integration, and the legacy
black Strata application/taskbar/tray icons with a light rounded backing so they stay visible in dark mode. See [current manager documentation](docs/MANAGER.zh-CN.md).
The original client documentation below is retained for reference.

A self-drawn Windows shell for the KVMem console. One small EXE, no separate browser
window: the title bar and the metric column are painted with GDI, the chat and the
configuration pages are the console's own web UI shown in an embedded WebView2 view that
only exists while its tab is open.

![chat page](docs/panel.png)

## Features

- **Two tabs, right-aligned**:
  - **聊天** — the console's **own chat module**, embedded in the window. The console shell's
    own header (brand / navigation / appearance selectors) is hidden, so the chat fills the
    tab; the native metric column (service, GPU, tok/s, context, CPU/RAM, recent requests)
    stays on the right.
  - **控制台** — the console's launcher page `/monitor/#config` (启动配置 / 监控 / 后台日志 / 关于).
    Its chat entry is hidden there: chat lives in the 聊天 tab only.
- **No external browser**: the page runs inside the window; leaving a tab destroys the
  WebView2 environment and releases the memory. `F5` rebuilds the current view (close and
  recreate the environment), so a wedged page can always be recovered.
- **Window first**: the window appears in ~0.2 s; the console is connected to (or started)
  in the background, with starting/failure states and a Retry button in the UI.
- **Desktop behaviour**: single instance, minimize to taskbar, close to tray, tray menu
  (show / start last configuration / stop service / data folder / quit).
- **Tiny footprint when hidden**: ~4 MB working set minimized or in the tray.

## Requirements

| | |
|---|---|
| OS | Windows 10 1809+ or Windows 11, x64 |
| Runtime | [Microsoft Edge WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) (preinstalled on Windows 11) |
| KVMem | A KVMem installation (packaged UI + console) |
| Build | Go 1.25+, `CGO_ENABLED=0` (no C toolchain, no third-party Go modules) |

## Quick start

1. Build or download `KVMem-Manager.exe`.
2. Put it in the **KVMem package root**, next to `START-HERE-CN.bat` / `START-HERE-EN.bat`
   (the client looks for `scripts/local-console.py`, `runtime/python/python.exe`,
   `ui/monitor/index.html`, `ui/dist/index.html`).
3. Double-click it. A running console of that installation is reused; otherwise one is
   started for you.

The browser launcher keeps working unchanged; both front ends can coexist.

## Build and test

```bat
build.cmd                         :: -> out\KVMem-Manager.exe (windowsgui, trimmed)
go test ./...                     :: console API decoding and port helpers
out\KVMem-Manager.exe --self-test         :: struct layout, window, layout geometry, WebView2, tray
out\KVMem-Manager.exe --render-shot a.png :: render one frame of the native chrome
out\KVMem-Manager.exe --smoke             :: show → minimize → restore → tray → quit
out\KVMem-Manager.exe --web-test a.png --console-url http://127.0.0.1:18500
                                  :: console tab + F5 rebuild against testdata/fakeconsole
out\KVMem-Manager.exe --page console      :: start on the console tab (screenshots/tests)
out\KVMem-Manager.exe --version
```

`testdata/fakeconsole` is a stand-in console (status, snapshot, logs, a minimal
`/monitor/` page and `/chat/view/`) so the UI can be exercised without a model.

## How it talks to KVMem

| Endpoint | Used for |
|---|---|
| `GET /api/launcher/info` | connection, capabilities, saved draft, backends, GPUs |
| `GET /api/launcher/status` | service state, model, port, instance (metric column, tray tip) |
| `GET /api/monitor/snapshot` | GPU/CPU/RAM, throughput, context, recent requests |
| `POST /api/launcher/{save,preview,start,stop}` | draft handling and service control |

Everything else (chat, launch configuration, logs) is done by the console's own pages inside
the embedded view, so there is no second implementation to keep in sync. Responses are
decoded tolerantly (pointer fields, unknown keys ignored; numbers may be JSON strings).

## Data files

| File | Purpose |
|---|---|
| `%LOCALAPPDATA%\KVMemDesktop\settings.json` | window geometry, port, behaviour flags |
| `%LOCALAPPDATA%\KVMemDesktop\console.log` | console process output |
| `%LOCALAPPDATA%\KVMemDesktop\panel.log` | client log |
| `%LOCALAPPDATA%\KVMemDesktop\WebView2\` | embedded page profile (only while a tab is open) |

## Limitations

- Windows only (Win32 + WebView2); no macOS/Linux build.
- Both tabs need the WebView2 runtime (the chat is the console's web UI).
- The native metric column and the console's own monitor page show overlapping data; the
  column exists so the numbers stay visible while you chat.

## Implementation notes

`reference/NOTES.md` documents the non-obvious parts: the borderless frame
(`WM_NCCALCSIZE` / `WM_GETMINMAXINFO` / `WM_NCHITTEST`), the memory release order
(`GC → FreeOSMemory → SetProcessWorkingSetSize`), the single-instance mutex, the WebView2
internal export and its borrowed reference, the console connection state machine, and how
the chat tab is switched to the console's chat view.

## License

Apache License 2.0 — see [LICENSE](LICENSE). No third-party Go modules; no WebView2 loader
DLL is shipped (the installed runtime is used).
