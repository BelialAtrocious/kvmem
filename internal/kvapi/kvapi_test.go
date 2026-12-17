package kvapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &Client{Base: server.URL}
}

// TestStatusTolerance proves that a new or older console cannot break decoding:
// missing fields, unknown fields and renamed nesting must all be tolerated.
func TestStatusTolerance(t *testing.T) {
	cases := map[string]string{
		"minimal": `{"state":"ready"}`,
		"full":    `{"state":"ready","instance":"i1","url":"http://x","pid":7,"active_config":{"parameters":{"Model":"M.gguf","Backend":"polystrata","Port":18200}}}`,
		"extra":   `{"state":"ready","instance":"i9","future":{"a":1},"active_config":{"parameters":{"Model":"N.gguf","Backend":"polystrata","Port":18201,"Extra":true}}}`,
	}
	for name, body := range cases {
		client := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		})
		status, err := client.Status()
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", name, err)
		}
		if status.State != "ready" {
			t.Fatalf("%s: state = %q", name, status.State)
		}
	}
}

func TestErrorEnvelope(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"模型路径无效"}`))
	})
	_, err := client.Status()
	if err == nil {
		t.Fatal("expected an error")
	}
	apiErr, ok := err.(*Error)
	if !ok {
		t.Fatalf("error type %T", err)
	}
	if apiErr.Status != 400 || !strings.Contains(apiErr.Message, "模型路径无效") {
		t.Fatalf("unexpected error: %+v", apiErr)
	}
}

func TestInfoProtocol(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"token":"t","console_root":"C:\\kv","console_protocol":1,"backends":["polystrata"]}`))
	})
	info, err := client.Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Token != "t" || !info.ProtocolSupported() || len(info.Backends) != 1 {
		t.Fatalf("unexpected info: %+v", info)
	}
}

// TestInfoRealShape mirrors the real console: memory_mib is a string, and
// workers / status / draft are nested objects.
func TestInfoRealShape(t *testing.T) {
	body := `{
		"token":"tk","console_root":"D:\\Programs\\kvmem-v0.20.poly1",
		"console_protocol":1,"backends":["polystrata"],
		"gpus":[{"uuid":"GPU-1","name":"RTX","memory_mib":"4096","vendor":"nvidia"}],
		"workers":{"polystrata":{"path":"x","available":true}},
		"status":{"state":"stopped"},
		"draft":{"schema_version":1,"parameters":{"Backend":"polystrata"}}
	}`
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})
	info, err := client.Info()
	if err != nil {
		t.Fatalf("real-shape info must decode: %v", err)
	}
	if len(info.Gpus) != 1 || info.Gpus[0].MemoryMiB.Float() != 4096 {
		t.Fatalf("unexpected gpus: %+v", info.Gpus)
	}
	if len(info.Draft) == 0 || info.Token != "tk" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestPickPort(t *testing.T) {
	port := PickPort(0)
	if port < 1 || port > 65535 {
		t.Fatalf("bad port %d", port)
	}
}
