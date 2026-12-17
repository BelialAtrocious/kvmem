// A local integration fixture that serves the upstream launcher assets with
// the manager script. No model, GPU, real package or user settings are touched.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func main() {
	assets := flag.String("assets", "", "directory of downloaded ui_monitor_* upstream assets")
	script := flag.String("script", "cmd/kvmem/manager.js", "embedded manager script")
	port := flag.Int("port", 18501, "local test port")
	flag.Parse()
	var mu sync.Mutex
	draft := json.RawMessage(`{"schema_version":1,"parameters":{"Backend":"llamacpp","Model":"C:\\Models\\demo.gguf","Gpu":"GPU-test","WorkerArgs":["--verbosity","3"]}}`)
	running, failSave := false, false
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("/api/launcher/info", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		reply(w, map[string]any{"console_root": "C:\\ManagerTest", "state_dir": "fixture", "token": "fixture-token", "platform": "windows", "backends": []string{"llamacpp", "ninfer", "polystrata"}, "draft": draft, "status": map[string]any{"state": "stopped"}, "gpus": []map[string]any{{"uuid": "GPU-test", "name": "Test GPU", "memory_mib": 16384}}, "workers": map[string]any{}, "native_options": map[string]any{"llamacpp": []string{}, "ninfer": []string{}, "polystrata": []string{}}, "budget_adjustment": false})
	})
	mux.HandleFunc("/api/launcher/status", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		state := "stopped"
		if running {
			state = "ready"
		}
		var config any
		_ = json.Unmarshal(draft, &config)
		reply(w, map[string]any{"state": state, "active_config": config, "instance": "test", "url": "http://127.0.0.1:18200"})
	})
	mux.HandleFunc("/api/launcher/save", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if failSave {
			w.WriteHeader(500)
			reply(w, map[string]any{"error": "fixture save failure"})
			return
		}
		if r.Header.Get("X-KVMem-Token") != "fixture-token" {
			w.WriteHeader(403)
			reply(w, map[string]any{"error": "missing token"})
			return
		}
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(400)
			return
		}
		draft = body
		reply(w, draft)
	})
	mux.HandleFunc("/fixture/state", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" {
			var p struct {
				Running  bool `json:"running"`
				FailSave bool `json:"fail_save"`
			}
			_ = json.NewDecoder(r.Body).Decode(&p)
			running, failSave = p.Running, p.FailSave
		}
		reply(w, map[string]any{"draft": draft, "running": running, "fail_save": failSave})
	})
	mux.HandleFunc("/manager.js", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, *script) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { reply(w, map[string]any{}) })
	mux.HandleFunc("/monitor/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/monitor/")
		if name == "" {
			name = "index.html"
		}
		if strings.ContainsAny(name, "/\\") {
			http.NotFound(w, r)
			return
		}
		file := filepath.Join(*assets, "ui_monitor_"+name)
		if name == "index.html" {
			data, err := os.ReadFile(file)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, strings.Replace(string(data), "<head>", "<head><script src='/manager.js'></script>", 1))
			return
		}
		http.ServeFile(w, r, file)
	})
	log.Printf("manager fixture: http://127.0.0.1:%d/monitor/#config", *port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", *port), mux))
}
