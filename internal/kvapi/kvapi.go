// Package kvapi is the only place that knows the KVMem console's HTTP surface.
//
// Everything the client needs comes from these endpoints, and responses are
// decoded tolerantly (pointer fields, unknown keys ignored) so a newer or older
// console keeps working: version updates only change this file.
package kvapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultPort is the console's default port.
const DefaultPort = 18199

// PortSpan is how many ports after the configured one we will probe.
const PortSpan = 50

// Error is a normalised console failure.
type Error struct {
	Kind    string // "http", "network", "decode", "protocol"
	Status  int
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("%s error (status %d)", e.Kind, e.Status)
}

// Client talks to one console instance.
type Client struct {
	Base  string
	Token string
}

// Number accepts a JSON number or a numeric string, so that a console that
// serialises a value differently does not break decoding.
type Number float64

func (n *Number) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "" || text == "null" {
		*n = 0
		return nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = Number(value)
	return nil
}

// Float returns the value as float64.
func (n *Number) Float() float64 {
	if n == nil {
		return 0
	}
	return float64(*n)
}

// Gpu is one entry of Info.Gpus.
type Gpu struct {
	UUID      string  `json:"uuid"`
	Name      string  `json:"name"`
	MemoryMiB *Number `json:"memory_mib"`
	Vendor    string  `json:"vendor"`
}

// Info is GET /api/launcher/info.
type Info struct {
	ConsoleRoot     string `json:"console_root"`
	StateDir        string `json:"state_dir"`
	Token           string `json:"token"`
	Platform        string `json:"platform"`
	ListenHost      string `json:"listen_host"`
	ConsoleProtocol *int   `json:"console_protocol"`

	ModelLibraryVersion       *int `json:"model_library_version"`
	FileBrowserVersion        *int `json:"file_browser_version"`
	ModelInspectionVersion    *int `json:"model_inspection_version"`
	KvCacheVersion            *int `json:"kv_cache_version"`
	QueryScoringVersion       *int `json:"query_scoring_version"`
	RecallStrategyVersion     *int `json:"recall_strategy_version"`
	WorkerCapabilitiesVersion *int `json:"worker_capabilities_version"`

	Backends []string        `json:"backends"`
	Gpus     []Gpu           `json:"gpus"`
	Workers  json.RawMessage `json:"workers"`

	Draft json.RawMessage `json:"draft"`
}

// Status is GET /api/launcher/status.
type Status struct {
	State        string `json:"state"`
	URL          string `json:"url"`
	PID          *int   `json:"pid"`
	Instance     string `json:"instance"`
	ExitCode     *int   `json:"exit_code"`
	ActiveConfig struct {
		Parameters struct {
			Model   string  `json:"Model"`
			Backend string  `json:"Backend"`
			Port    float64 `json:"Port"`
		} `json:"parameters"`
	} `json:"active_config"`
}

// GpuSample is one GPU inside a snapshot.
type GpuSample struct {
	Name        string   `json:"name"`
	Utilization *float64 `json:"utilization_percent"`
	Used        *float64 `json:"used_bytes"`
	Total       *float64 `json:"total_bytes"`
	Temp        *float64 `json:"temperature_c"`
	Power       *float64 `json:"power_w"`
}

// ActiveRequest is one live request row.
type ActiveRequest struct {
	Status          string   `json:"status"`
	PromptTokens    *float64 `json:"prompt_tokens"`
	GeneratedTokens *float64 `json:"generated_tokens"`
	Limit           *float64 `json:"limit"`
	DecodeTps       *float64 `json:"decode_tps"`
	PrefillTps      *float64 `json:"prefill_tps"`
}

// RecentRequest is one finished request row.
type RecentRequest struct {
	Status          string   `json:"status"`
	GeneratedTokens *float64 `json:"generated_tokens"`
	DecodeTps       *float64 `json:"decode_tps"`
	ElapsedMs       *float64 `json:"elapsed_ms"`
}

// Snapshot is GET /api/monitor/snapshot.
type Snapshot struct {
	Active      []ActiveRequest `json:"active"`
	Recent      []RecentRequest `json:"recent"`
	QueuedCount int             `json:"queued_count"`
	Hardware    struct {
		CPUPercent *float64    `json:"cpu_percent"`
		RamUsed    *float64    `json:"ram_used_bytes"`
		RamTotal   *float64    `json:"ram_total_bytes"`
		Gpus       []GpuSample `json:"gpus"`
	} `json:"hardware"`
	Kvmem struct {
		OwnHistoryHits *float64 `json:"own_history_hits"`
		HistoryMisses  *float64 `json:"history_misses"`
	} `json:"kvmem"`
}

// LogChunk is GET /api/launcher/logs.
type LogChunk struct {
	Protocol  *int     `json:"protocol"`
	Session   string   `json:"session"`
	Backend   string   `json:"backend"`
	Model     string   `json:"model"`
	Running   *bool    `json:"running"`
	ExitCode  *int     `json:"exit_code"`
	Available *bool    `json:"available"`
	Bytes     *float64 `json:"bytes"`
	UpdatedAt *float64 `json:"updated_at"`
	Truncated *bool    `json:"truncated"`
	Pending   *bool    `json:"pending"`
	Revision  string   `json:"revision"`
	Text      *string  `json:"text"` // nil when the revision is unchanged
}

// Preview is the plan returned by POST /api/launcher/preview.
type Preview struct {
	Argv      []string `json:"argv"`
	Preflight struct {
		Port          *float64 `json:"port"`
		ListenHost    string   `json:"listen_host"`
		PortAvailable *bool    `json:"port_available"`
	} `json:"preflight"`
}

// ----------------------------------------------------------------- helpers --

func HTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
		},
	}
}

func (c *Client) get(path string, out any, timeout time.Duration) error {
	resp, err := HTTPClient(timeout).Get(c.Base + path)
	if err != nil {
		return &Error{Kind: "network", Message: err.Error()}
	}
	defer resp.Body.Close()
	return decode(resp, path, out)
}

func (c *Client) post(path string, body any, out any, timeout time.Duration) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return &Error{Kind: "decode", Message: err.Error()}
	}
	req, err := http.NewRequest(http.MethodPost, c.Base+path, bytes.NewReader(payload))
	if err != nil {
		return &Error{Kind: "network", Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("X-KVMem-Token", c.Token)
	}
	resp, err := HTTPClient(timeout).Do(req)
	if err != nil {
		return &Error{Kind: "network", Message: err.Error()}
	}
	defer resp.Body.Close()
	return decode(resp, path, out)
}

func decode(resp *http.Response, path string, out any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return &Error{Kind: "network", Message: err.Error()}
	}
	if resp.StatusCode != http.StatusOK {
		message := strings.TrimSpace(string(body))
		var envelope struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &envelope) == nil && envelope.Error != "" {
			message = envelope.Error
		}
		if message == "" {
			message = fmt.Sprintf("%s returned %d", path, resp.StatusCode)
		}
		return &Error{Kind: "http", Status: resp.StatusCode, Message: message}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &Error{Kind: "decode", Message: path + ": " + err.Error()}
	}
	return nil
}

// ------------------------------------------------------------------ client --

func (c *Client) Info() (Info, error) {
	var info Info
	err := c.get("/api/launcher/info", &info, 3*time.Second)
	return info, err
}

func (c *Client) Status() (Status, error) {
	var status Status
	err := c.get("/api/launcher/status", &status, 3*time.Second)
	return status, err
}

func (c *Client) Snapshot() (Snapshot, error) {
	var snapshot Snapshot
	err := c.get("/api/monitor/snapshot", &snapshot, 5*time.Second)
	return snapshot, err
}

func (c *Client) Logs(revision string) (LogChunk, error) {
	var chunk LogChunk
	path := "/api/launcher/logs"
	if revision != "" {
		path += "?revision=" + revision
	}
	err := c.get(path, &chunk, 5*time.Second)
	return chunk, err
}

func (c *Client) Save(config json.RawMessage) (json.RawMessage, error) {
	var saved json.RawMessage
	if err := c.post("/api/launcher/save", config, &saved, 15*time.Second); err != nil {
		return nil, err
	}
	return saved, nil
}

func (c *Client) Preview(config json.RawMessage) (Preview, error) {
	var preview Preview
	err := c.post("/api/launcher/preview", config, &preview, 120*time.Second)
	return preview, err
}

func (c *Client) Start(config json.RawMessage) error {
	return c.post("/api/launcher/start", config, nil, 300*time.Second)
}

func (c *Client) Stop() error {
	return c.post("/api/launcher/stop", struct{}{}, nil, 60*time.Second)
}

// ----------------------------------------------------------------- probing --

// SamePath compares two paths case-insensitively.
func SamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ca, errA := filepath.Abs(a)
	cb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

func BaseForPort(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// ProbeTimeout is short on purpose: a port that is listening but not answering
// must not stall console discovery or startup.
const ProbeTimeout = 800 * time.Millisecond

// FindConsole returns the console of this installation, if one is running.
// Only a short window after the preferred port is scanned.
func FindConsole(packageRoot string, firstPort int) (*Client, Info, int, bool) {
	for offset := 0; offset < 16 && offset < PortSpan; offset++ {
		port := firstPort + offset
		base := BaseForPort(port)
		client := &Client{Base: base}
		info, err := client.getInfo(ProbeTimeout)
		if err != nil || !SamePath(info.ConsoleRoot, packageRoot) {
			continue
		}
		return &Client{Base: base, Token: info.Token}, info, port, true
	}
	return nil, Info{}, 0, false
}

// getInfo reads /api/launcher/info with an explicit timeout.
func (c *Client) getInfo(timeout time.Duration) (Info, error) {
	var info Info
	err := c.get("/api/launcher/info", &info, timeout)
	return info, err
}

// WaitConsole polls until the console answers or the timeout expires.
func WaitConsole(base string, timeout time.Duration, exited func() bool) (Client, Info, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		client := &Client{Base: base}
		if info, err := client.getInfo(ProbeTimeout); err == nil {
			return Client{Base: base, Token: info.Token}, info, nil
		}
		if exited != nil && exited() {
			return Client{}, Info{}, &Error{Kind: "network", Message: "控制台在就绪前退出"}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return Client{}, Info{}, &Error{Kind: "network", Message: "控制台未在超时内就绪"}
}

// ProtocolSupported reports whether this client understands the console.
func (i Info) ProtocolSupported() bool {
	if i.ConsoleProtocol == nil {
		return true // older console: assume compatible
	}
	return *i.ConsoleProtocol == 1
}

// PortFree reports whether a loopback port can be bound.
func PortFree(port int) bool {
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	listener.Close()
	return true
}

// PickPort returns a free loopback port at or after preferred.
func PickPort(preferred int) int {
	if preferred < 1 || preferred > 65535 {
		preferred = DefaultPort
	}
	for port := preferred; port < preferred+PortSpan && port <= 65535; port++ {
		if PortFree(port) {
			return port
		}
	}
	if listener, err := net.Listen("tcp4", "127.0.0.1:0"); err == nil {
		port := listener.Addr().(*net.TCPAddr).Port
		listener.Close()
		return port
	}
	return preferred
}
