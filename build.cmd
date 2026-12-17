@echo off
rem Build KVMem-Manager.exe with the Go toolchain (no third-party modules, no cgo).
setlocal
set "HERE=%~dp0"
if "%CGO_ENABLED%"=="" set CGO_ENABLED=0

where go >nul 2>nul
if errorlevel 1 (
  echo Go toolchain not found in PATH. Install Go 1.25+ or add it to PATH.
  exit /b 1
)

if not exist "%HERE%out" mkdir "%HERE%out"
pushd "%HERE%"
go run github.com/akavel/rsrc@v0.10.2 -ico assets\kvmem.ico -o cmd\kvmem\resource_windows_amd64.syso
if errorlevel 1 (
  popd
  echo Icon resource generation failed.
  exit /b 1
)
go build -trimpath -ldflags "-H windowsgui -s -w" -o out\KVMem-Manager.exe .\cmd\kvmem
if errorlevel 1 (
  popd
  echo Build failed.
  exit /b 1
)
popd
echo Built out\KVMem-Manager.exe
exit /b 0
