package tray

import (
	_ "embed"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/getlantern/systray"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

//go:embed icon.ico
var trayIcon []byte

// Tray 系统托盘
type Tray struct {
	refreshFunc func() error
	stopFunc    func()
	mStatus     *systray.MenuItem
	mHealth     *systray.MenuItem
	mToken      *systray.MenuItem
	mAuth       *systray.MenuItem
}

// NewTray 创建托盘
func NewTray(refreshFunc func() error, stopFunc func()) *Tray {
	return &Tray{
		refreshFunc: refreshFunc,
		stopFunc:    stopFunc,
	}
}

// Run 运行托盘（阻塞）
func (t *Tray) Run() {
	systray.Run(t.onReady, t.onExit)
}

func (t *Tray) onReady() {
	systray.SetIcon(trayIcon)
	systray.SetTitle("ZTO API Proxy")
	systray.SetTooltip("中通 API 代理服务 v3.0.0")

	// --- 状态子菜单 ---
	mStatusGroup := systray.AddMenuItem("服务状态", "")
	mStatusGroup.Disable()
	t.mStatus = mStatusGroup.AddSubMenuItem("状态: 启动中...", "服务运行状态")
	t.mStatus.Disable()
	t.mHealth = mStatusGroup.AddSubMenuItem("健康: 检测中...", "健康监测状态")
	t.mHealth.Disable()
	t.mToken = mStatusGroup.AddSubMenuItem("Token: 检测中...", "认证 Token 状态")
	t.mToken.Disable()
	t.mAuth = mStatusGroup.AddSubMenuItem("认证: 关闭", "API Key 认证状态")
	t.mAuth.Disable()

	systray.AddSeparator()

	// --- 快速操作 ---
	mDashboard := systray.AddMenuItem("打开仪表盘", "在浏览器中打开仪表盘")
	mRefresh := systray.AddMenuItem("刷新 Token", "手动刷新认证 Token")

	systray.AddSeparator()

	// --- 文件操作 ---
	mLogs := systray.AddMenuItem("打开日志", "打开日志文件夹")
	mConfig := systray.AddMenuItem("打开配置", "打开配置文件夹")
	mExports := systray.AddMenuItem("打开导出", "打开数据导出文件夹")

	systray.AddSeparator()

	// --- API 信息 ---
	cfg := config.GetConfig()
	mPort := systray.AddMenuItem(fmt.Sprintf("端口: %d", cfg.Port), "API 监听端口")
	mPort.Disable()
	mApiDocs := systray.AddMenuItem("API 文档", "在浏览器中打开 API 文档")

	systray.AddSeparator()

	// 退出
	mQuit := systray.AddMenuItem("退出", "退出程序")

	// 事件处理
	go func() {
		for {
			select {
			case <-mDashboard.ClickedCh:
				cfg := config.GetConfig()
				url := fmt.Sprintf("http://localhost:%d", cfg.Port)
				openURL(url)

			case <-mRefresh.ClickedCh:
				logger.Info("用户触发手动刷新")
				if t.refreshFunc != nil {
					if err := t.refreshFunc(); err != nil {
						logger.Error("手动刷新失败: %v", err)
					}
				}

			case <-mLogs.ClickedCh:
				cfg := config.GetConfig()
				logsDir := filepath.Join(cfg.DataDir, "logs")
				os.MkdirAll(logsDir, 0755)
				openFolder(logsDir)

			case <-mConfig.ClickedCh:
				cfg := config.GetConfig()
				openFolder(cfg.DataDir)

			case <-mExports.ClickedCh:
				cfg := config.GetConfig()
				exportsDir := filepath.Join(cfg.DataDir, "exports")
				os.MkdirAll(exportsDir, 0755)
				openFolder(exportsDir)

			case <-mApiDocs.ClickedCh:
				cfg := config.GetConfig()
				url := fmt.Sprintf("http://localhost:%d/api/v1/docs", cfg.Port)
				openURL(url)

			case <-mQuit.ClickedCh:
				logger.Info("用户退出程序")
				if t.stopFunc != nil {
					t.stopFunc()
				}
				systray.Quit()
				return
			}
		}
	}()

	logger.Info("系统托盘已启动")
}

func (t *Tray) onExit() {
	logger.Info("系统托盘已退出")
}

// UpdateStatus 更新状态
func (t *Tray) UpdateStatus(status string) {
	systray.SetTooltip(fmt.Sprintf("中通 API 代理服务 - %s", status))
	if t.mStatus != nil {
		t.mStatus.SetTitle(fmt.Sprintf("状态: %s", status))
	}
}

// UpdateHealth 更新健康状态
func (t *Tray) UpdateHealth(health string) {
	if t.mHealth != nil {
		t.mHealth.SetTitle(fmt.Sprintf("健康: %s", health))
	}
}

// UpdateToken 更新 Token 状态
func (t *Tray) UpdateToken(valid bool, info string) {
	if t.mToken != nil {
		if valid {
			t.mToken.SetTitle(fmt.Sprintf("Token: 有效 (%s)", info))
		} else {
			t.mToken.SetTitle("Token: 无效")
		}
	}
}

// UpdateAuth 更新认证状态
func (t *Tray) UpdateAuth(enabled bool) {
	if t.mAuth != nil {
		if enabled {
			t.mAuth.SetTitle("认证: 已启用")
		} else {
			t.mAuth.SetTitle("认证: 已关闭")
		}
	}
}

// openURL 打开浏览器
func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	cmd.Start()
}

// openFolder 打开文件夹
func openFolder(dir string) {
	cmd := exec.Command("explorer", dir)
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	cmd.Start()
}

// Ensure http import is used (for future health check integration)
var _ = http.StatusOK
