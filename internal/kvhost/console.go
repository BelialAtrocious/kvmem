package kvhost

// Local console process management. All HTTP lives in internal/kvapi; this
// package only knows how to start the bundled Python console and how to find
// the installation.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const detachedProcess = 0x00000008

// BundledWorker reports whether the package ships an inference worker.
func BundledWorker(packageRoot string) bool {
	candidates := []string{
		"ninfer-kvmem-server.exe", "ninfer-serve.exe", "llama-kvmem-server.exe",
		"bin/radiance-kvmem-server.exe", "bin/ninfer-kvmem-server.exe", "bin/ninfer-serve.exe",
		"bin/llama-kvmem-server.exe", "workers/ninfer/ninfer-kvmem-server.exe",
		"workers/ninfer/ninfer-serve.exe", "workers/llamacpp/llama-kvmem-server.exe",
		"workers/polystrata/strata-poly.exe",
	}
	for _, name := range candidates {
		if FileExists(filepath.Join(packageRoot, filepath.FromSlash(name))) {
			return true
		}
	}
	return false
}

// ConsoleEnvironment mirrors start-ui.ps1's environment for the console.
func ConsoleEnvironment(packageRoot string) []string {
	env := os.Environ()
	prependPath := func(extra string) {
		for i, item := range env {
			if len(item) >= 5 && strings.EqualFold(item[:5], "PATH=") {
				env[i] = "PATH=" + extra + string(os.PathListSeparator) + item[5:]
				return
			}
		}
		env = append(env, "PATH="+extra)
	}
	if DirExists(filepath.Join(packageRoot, "bin")) && FileExists(filepath.Join(packageRoot, "bin", "amdhip64_7.dll")) {
		env = append(env,
			"ROCM_PATH="+packageRoot, "HIP_PATH="+packageRoot,
			"RADIANCE_LOAD_STAGING_MIB=128", "RADIANCE_LOAD_WORKERS=1",
			"RADIANCE_LOAD_WINDOW_MIB=16", "RADIANCE_LOAD_RELEASE_PAGES=1")
		prependPath(filepath.Join(packageRoot, "bin"))
	} else if rocm := filepath.Join(packageRoot, "workers", "polystrata", "rocm"); FileExists(filepath.Join(rocm, "bin", "amdhip64_7.dll")) {
		env = append(env, "ROCM_PATH="+rocm, "HIP_PATH="+rocm)
		prependPath(filepath.Join(rocm, "bin"))
	}
	if cuda := filepath.Join(packageRoot, "runtime", "cuda"); DirExists(cuda) {
		prependPath(cuda)
	}
	return env
}

// StartConsole runs the bundled Python console with its output going to a file
// handle (never a pipe), so closing the client does not break the model.
func StartConsole(packageRoot string, port int, language, logPath string) (*exec.Cmd, error) {
	python := filepath.Join(packageRoot, "runtime", "python", "python.exe")
	if !FileExists(python) {
		return nil, errors.New("缺少内置 Python 运行时，请解压完整的 KVMem 安装包")
	}
	script := filepath.Join(packageRoot, "scripts", "local-console.py")
	if !FileExists(script) {
		return nil, errors.New("缺少 scripts/local-console.py")
	}
	args := []string{
		"-X", "utf8", "-I", script,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--state-dir", filepath.Join(packageRoot, "build", "local-console"),
		"--language", language,
	}
	if BundledWorker(packageRoot) {
		args = append(args, "--prefer-bundled-worker")
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(python, args...)
	cmd.Dir = packageRoot
	cmd.Env = ConsoleEnvironment(packageRoot)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: detachedProcess}
	err = cmd.Start()
	logFile.Close()
	if err != nil {
		return nil, err
	}
	return cmd, nil
}
