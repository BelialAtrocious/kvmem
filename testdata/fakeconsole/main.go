// Command fakeconsole is a stand-in for the KVMem local console, used by the
// client's tests so chat, logs and the embedded page can be verified without a
// model. It is not part of the shipped build (it lives under testdata).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

var variant string

func main() {
	port := flag.Int("port", 18500, "listen port")
	flag.StringVar(&variant, "variant", "full", "response variant: full | minimal | extra | error")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/launcher/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"console_root":      `D:\Programs\kvmem-v0.20.poly1`,
			"state_dir":         `D:\Programs\kvmem-v0.20.poly1\build\local-console`,
			"token":             "fake-token",
			"platform":          "windows",
			"listen_host":       "127.0.0.1",
			"console_protocol":  1,
			"backends":          []string{"polystrata"},
			"gpus":              []map[string]any{{"uuid": "GPU-fake-uuid-0001", "name": "Fake GPU", "memory_mib": 16384}},
			"file_browser_version": 1,
			"draft": map[string]any{
				"schema_version": 1,
				"parameters":     map[string]any{"Backend": "polystrata", "Model": "Qwen4-35B-A3B-Q4_K_M.gguf"},
			},
		})
	})
	mux.HandleFunc("/api/launcher/status", func(w http.ResponseWriter, r *http.Request) {
		switch variant {
		case "minimal":
			writeJSON(w, map[string]any{"state": "ready"})
			return
		case "error":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"引擎返回了一个可读的错误"}`)
			return
		case "extra":
			writeJSON(w, map[string]any{
				"state":    "ready",
				"instance": "fake-instance-extra",
				"unknown_future_field": map[string]any{"whatever": 1},
				"active_config": map[string]any{
					"parameters": map[string]any{"Model": "M.gguf", "Backend": "polystrata", "Port": 18200},
				},
			})
			return
		}
		writeJSON(w, map[string]any{
			"state":    "ready",
			"instance": "fake-instance-1",
			"url":      "http://127.0.0.1:18200",
			"pid":      4242,
			"active_config": map[string]any{
				"parameters": map[string]any{
					"Backend": "polystrata",
					"Model":   `D:\Programs\Models\Qwen4-35B-A3B-Q4_K_M.gguf`,
					"Port":    18200,
				},
			},
		})
	})
	mux.HandleFunc("/api/monitor/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"active": []map[string]any{{
				"status": "generating", "prompt_tokens": 18342, "generated_tokens": 2048,
				"limit": 262144, "decode_tps": 37.4, "prefill_tps": 412.0,
			}},
			"recent": []map[string]any{
				{"status": "completed", "generated_tokens": 512, "decode_tps": 41.2, "elapsed_ms": 14000},
				{"status": "completed", "generated_tokens": 1024, "decode_tps": 35.9, "elapsed_ms": 31000},
			},
			"queued_count": 1,
			"hardware": map[string]any{
				"cpu_percent": 23.0, "ram_used_bytes": 2e10, "ram_total_bytes": 3.4e10,
				"gpus": []map[string]any{{
					"name": "NVIDIA GeForce RTX 5070 Ti", "utilization_percent": 62.0,
					"used_bytes": 6.6e9, "total_bytes": 1.7e10, "temperature_c": 61.0, "power_w": 182.0,
				}},
			},
			"kvmem": map[string]any{"own_history_hits": 128, "history_misses": 12},
		})
	})
	mux.HandleFunc("/api/launcher/logs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"protocol": 1, "session": "fake", "backend": "polystrata", "model": "M.gguf",
			"running": true, "available": true, "bytes": 42, "revision": "rev-1",
			"text": "fake console log line 1\nline 2\n",
		})
	})
	mux.HandleFunc("/api/launcher/save", func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})
	mux.HandleFunc("/api/launcher/preview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"argv": []string{"strata-poly.exe", "--port", "18200"},
			"preflight": map[string]any{"port": 18200, "listen_host": "127.0.0.1", "port_available": true},
		})
	})
	mux.HandleFunc("/api/launcher/start", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": "starting"})
	})
	mux.HandleFunc("/api/launcher/stop", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": "stopped"})
	})
	mux.HandleFunc("/api/chat/context", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"instance": "fake-instance-1", "state": "ready"})
	})
	mux.HandleFunc("/api/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("chat request: %s", r.Header.Get("X-KVMem-Request"))
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		flusher, _ := w.(http.Flusher)
		parts := []string{"你好", "，", "这是一个", "来自假服务的", "流式回答。", "\n\n1 + 1 = 2"}
		for _, part := range parts {
			event := map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": part}}}}
			raw, _ := json.Marshal(event)
			fmt.Fprintf(w, "data: %s\n\n", raw)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(40 * time.Millisecond)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	mux.HandleFunc("/api/chat/cancel", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"cancelled": true})
	})
	mux.HandleFunc("/monitor/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>KVMem · 运行监控</title>
<body style="margin:0;background:#0e1113;color:#eef1f3;font:14px 'Microsoft YaHei UI'">
<header class="s-header" style="padding:12px 16px;border-bottom:1px solid #2a3036">
  <nav class="s-nav">
    <button data-page="config">启动配置</button>
    <button data-page="chat">聊天</button>
    <button data-page="monitor">监控</button>
  </nav>
  <a href="../" data-chat-link>聊天 ↗</a>
</header>
<main style="padding:24px">
  <h1 style="font-size:18px">启动配置</h1>
  <p>假控制台页面：用于验证内嵌视图。</p>
</main>
</body>`)
	})
	// The console's own chat page, shown by the 聊天 tab.
	mux.HandleFunc("/chat/view/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>KVMem · 聊天</title>
<body style="margin:0;background:#0e1113;color:#eef1f3;font:14px 'Microsoft YaHei UI'">
<main style="display:flex;height:100vh">
  <aside style="width:200px;border-right:1px solid #2a3036;padding:12px">
    <strong>对话</strong>
    <p style="color:#8e979f">假控制台的聊天页</p>
  </aside>
  <section style="flex:1;display:flex;flex-direction:column;padding:16px">
    <div style="flex:1">这是控制台自带的聊天模块。</div>
    <div style="border:1px solid #2a3036;border-radius:8px;padding:10px">输入框（假）</div>
  </section>
</main>
</body>`)
	})
	address := fmt.Sprintf("127.0.0.1:%d", *port)
	log.Printf("fake console on http://%s (variant=%s)", address, variant)
	log.Fatal(http.ListenAndServe(address, mux))
}

func writeJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
