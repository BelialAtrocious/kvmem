package kvhost

// Finding the KVMem installation.

import (
	"path/filepath"
)

// PackageLooksValid reports whether dir is a complete KVMem package.
func PackageLooksValid(dir string) bool {
	if dir == "" {
		return false
	}
	for _, rel := range []string{
		filepath.Join("scripts", "local-console.py"),
		filepath.Join("runtime", "python", "python.exe"),
		filepath.Join("ui", "monitor", "index.html"),
		filepath.Join("ui", "dist", "index.html"),
	} {
		if !FileExists(filepath.Join(dir, rel)) {
			return false
		}
	}
	return true
}

// LocatePackage finds the KVMem installation: the recorded path, then the
// executable's own folder and its parents, then a folder picker.
func LocatePackage(s *Settings) (string, bool) {
	if s.PackageRoot != "" && PackageLooksValid(s.PackageRoot) {
		return s.PackageRoot, true
	}
	var candidates []string
	if dir := ExecutableDir(); dir != "" {
		candidates = append(candidates, dir)
		parent := dir
		for i := 0; i < 3; i++ {
			next := filepath.Dir(parent)
			if next == parent || next == "" {
				break
			}
			parent = next
			candidates = append(candidates, parent)
		}
	}
	for _, candidate := range candidates {
		if PackageLooksValid(candidate) {
			s.PackageRoot = candidate
			_ = SaveSettings(*s)
			return candidate, true
		}
	}
	chosen := ChooseFolder("选择 KVMem 安装目录（包含 START-HERE-CN.bat 的文件夹）")
	if chosen != "" {
		if PackageLooksValid(chosen) {
			s.PackageRoot = chosen
			_ = SaveSettings(*s)
			return chosen, true
		}
		MessageBox("KVMem",
			"这个目录不是完整的 KVMem 安装包：\n"+chosen+
				"\n\n需要同时包含：\n  runtime\\python\\python.exe\n  scripts\\local-console.py\n  ui\\monitor\\index.html\n  ui\\dist\\index.html",
			MbOK|MbIconError)
	}
	return "", false
}
