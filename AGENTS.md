# AGENTS.md

## Cursor Cloud specific instructions

### Project overview

ZTO API Proxy (中通 API 代理服务) — a Go-based Windows desktop application that proxies requests to ZTO Express internal APIs with automated token management. See `README.md` for full details.

### Platform limitation (Linux)

The codebase uses `syscall.SysProcAttr{HideWindow: true}` in `server/server.go` and `tray/tray.go`, which is a Windows-only struct field. This prevents native compilation on Linux. The code guards these calls with `runtime.GOOS == "windows"` checks, but Go requires all code to compile regardless of runtime conditions.

**Workaround:** Use `GOOS=windows` for full builds and vet/lint of the entire project:
```
GOOS=windows go build -o ZTO_API_Proxy.exe .
GOOS=windows go vet ./...
GOOS=windows staticcheck ./...
```

### Running tests

Most packages compile and test natively on Linux:
```
go test ./auth/ ./config/ ./health/ ./proxy/ ./query/ -v
```

The `server/` and `tray/` packages require Windows cross-compilation to compile:
```
GOOS=windows go test -c ./server/ -o /dev/null
```

Note: `health/` tests include a 60-second auto-recovery test (`TestHealthMonitor_AutoRecovery`); total test time is ~70s.

### System dependencies (Linux)

The `systray` library requires `libayatana-appindicator3-dev` on Linux for compilation:
```
sudo apt-get install -y libayatana-appindicator3-dev
```

### Lint

- `go vet` passes clean on all packages (use `GOOS=windows go vet ./...` for full coverage).
- `staticcheck` reports minor style warnings (capitalized error strings, one unused function) in existing code — these are pre-existing.
- `staticcheck` is installed at `~/go/bin/staticcheck`; add `~/go/bin` to `PATH`.
