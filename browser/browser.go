package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

// Browser 浏览器自动化
type Browser struct {
	chromeDataDir string
}

// NewBrowser 创建浏览器实例
func NewBrowser() *Browser {
	cfg := config.GetConfig()
	return &Browser{
		chromeDataDir: filepath.Join(cfg.DataDir, "chrome-data"),
	}
}

// RefreshToken 通过自动登录刷新 Token（带重试机制）
func (b *Browser) RefreshToken() error {
	const maxLoginAttempts = 2 // 最大登录尝试次数

	logger.Token("开始自动刷新 Token...")

	// 检查 Chrome 是否可用
	chromePath, err := b.findChromePath()
	if err != nil {
		logger.Error("Chrome 检测失败: %v", err)
		return fmt.Errorf("Chrome 未安装或路径无效: %w\n\n解决方法:\n1. 安装 Google Chrome 浏览器\n2. 或在配置文件中设置 chromePath 指向 Chrome 可执行文件路径", err)
	}
	logger.Token("Chrome 路径: %s", chromePath)

	if !b.isZBoxRunning() {
		return fmt.Errorf("宝盒未运行，无法自动登录")
	}

	var lastErr error

	for attempt := 1; attempt <= maxLoginAttempts; attempt++ {
		if attempt > 1 {
			logger.Token("第 %d 次登录尝试（跨日期可能需要二次登录）...", attempt)
			time.Sleep(3 * time.Second) // 重试前稍作等待
		}

		// 执行单次登录流程
		err := b.doSingleLogin(attempt)
		if err != nil {
			lastErr = err
			logger.Error("第 %d 次登录失败: %v", attempt, err)

			// 如果是人脸验证错误，立即停止重试
			if err == ErrFaceVerification {
				logger.Error("【重要提示】检测到需要人脸验证！")
				logger.Error("请按以下步骤操作：")
				logger.Error("1. 打开手机上的「中通宝盒」App")
				logger.Error("2. 按照App提示完成人脸认证")
				logger.Error("3. 认证完成后，再点击「立即刷新 Token」按钮")
				return fmt.Errorf("需要人脸验证，请在手机宝盒App中完成认证后再试")
			}
			continue
		}

		// 登录成功后验证 Token 有效性
		logger.Token("登录流程完成，验证 Token 有效性...")
		if err := b.verifyToken(); err != nil {
			lastErr = err
			logger.Warn("第 %d 次登录后验证失败: %v（可能需要二次登录）", attempt, err)
			continue
		}

		// 验证通过
		logger.Token("Token 刷新成功并验证通过（第 %d 次尝试）", attempt)
		return nil
	}

	// 所有尝试都失败
	logger.Error("Token 刷新失败：已尝试 %d 次登录均未成功", maxLoginAttempts)
	logger.Error("可能原因：1. 需要人脸验证 2. 网络问题 3. 宝盒App未登录")
	logger.Error("请检查手机宝盒App状态后，再点击「立即刷新 Token」")
	return fmt.Errorf("登录 %d 次后仍验证失败: %w", maxLoginAttempts, lastErr)
}

// ErrFaceVerification 人脸验证错误（需要用户手动操作）
var ErrFaceVerification = fmt.Errorf("需要人脸验证")

// doSingleLogin 执行单次登录流程
func (b *Browser) doSingleLogin(attempt int) error {
	ctx, cancel := b.createContext()
	defer cancel()

	// 超时设置为 180 秒，给用户足够时间完成人脸验证等操作
	ctx, timeoutCancel := context.WithTimeout(ctx, 180*time.Second)
	defer timeoutCancel()

	var cookies []*network.Cookie
	var screenshot []byte

	// 根据尝试次数调整等待时间
	initialWait := 10 * time.Second  // 等待页面加载
	afterClickWait := 5 * time.Second // 点击后短暂等待
	if attempt > 1 {
		initialWait = 12 * time.Second
		afterClickWait = 8 * time.Second
	}

	// 先测试 Chrome 是否能正常启动
	logger.Token("正在启动 Chrome...")
	err := chromedp.Run(ctx,
		chromedp.Navigate("https://www.zt-express.com"),

		// 1. 等待网页充分加载
		chromedp.Sleep(initialWait),

		// 2. 模拟人工点击一键登录
		b.tryClickLogin(),

		// 3. 点击后等待流程完成
		chromedp.Sleep(afterClickWait),

		// 4. 轮询获取 Cookie（最多等待 120 秒，给用户足够时间完成人脸验证等操作）
		chromedp.ActionFunc(func(ctx context.Context) error {
			maxWaitSeconds := 120 // 最多等待 120 秒
			faceVerifyDetected := false

			for i := 0; i < maxWaitSeconds/2; i++ { // 每 2 秒检测一次
				var err error
				cookies, err = network.GetCookies().Do(ctx)
				if err != nil {
					return err
				}

				// 检查是否已获取到核心 Cookie
				found := false
				for _, c := range cookies {
					if c.Name == "wyzdzjxhdnh" {
						found = true
						break
					}
				}
				if found {
					logger.Token("✓ 成功获取到核心 Token Cookie")
					return nil
				}

				// 检测页面状态
				var pageText string
				chromedp.Evaluate(`document.body.innerText`, &pageText).Do(ctx)

				// 检测人脸验证
				if strings.Contains(pageText, "人脸验证") || strings.Contains(pageText, "人脸识别") {
					if !faceVerifyDetected {
						faceVerifyDetected = true
						logger.Warn("═══════════════════════════════════════════")
						logger.Warn("检测到需要人脸验证！请在浏览器窗口中操作：")
						logger.Warn("1. 打开手机「中通宝盒」App")
						logger.Warn("2. 按照提示完成人脸认证")
						logger.Warn("3. 认证成功后浏览器会自动跳转")
						logger.Warn("程序将等待您完成操作（最多 %d 秒）...", maxWaitSeconds-i*2)
						logger.Warn("═══════════════════════════════════════════")
					}
				}

				// 每 10 秒显示一次等待状态
				if i > 0 && i%5 == 0 {
					logger.Token("等待登录完成... (%d/%d 秒)", i*2, maxWaitSeconds)
				}

				chromedp.Sleep(2 * time.Second).Do(ctx)
			}

			// 超时，检查最终状态
			var pageText string
			chromedp.Evaluate(`document.body.innerText`, &pageText).Do(ctx)

			// 截屏保存
			chromedp.CaptureScreenshot(&screenshot).Do(ctx)
			debugDir := filepath.Join(config.GetConfig().DataDir, "debug")
			os.MkdirAll(debugDir, 0755)
			screenshotPath := filepath.Join(debugDir, fmt.Sprintf("login_timeout_attempt%d.png", attempt))
			os.WriteFile(screenshotPath, screenshot, 0644)

			if faceVerifyDetected || strings.Contains(pageText, "人脸验证") || strings.Contains(pageText, "人脸识别") {
				logger.Error("人脸验证超时，请重新尝试")
				return ErrFaceVerification
			}

			logger.Warn("第 %d 次登录超时，截图已保存: %s", attempt, screenshotPath)
			return fmt.Errorf("登录超时，未能获取 wyzdzjxhdnh cookie (最终共 %d 个)", len(cookies))
		}),
	)

	if err != nil {
		return err
	}

	// 解析并保存 Token
	tokenData := &config.TokenData{
		Cookies:     make(map[string]string),
		LastRefresh: time.Now(),
	}

	for _, cookie := range cookies {
		if strings.Contains(cookie.Domain, "zt-express.com") {
			tokenData.Cookies[cookie.Name] = cookie.Value
			if cookie.Name == "wyandyy" {
				if cookie.Expires > 0 {
					tokenData.AppExpire = time.Unix(int64(cookie.Expires), 0)
					logger.Token("wyandyy 过期时间 (from cookie): %s", tokenData.AppExpire.Format("2006-01-02 15:04:05"))
				} else {
					tokenData.AppExpire = extractExpireTime(cookie.Value, 10)
				}
			} else if cookie.Name == "wyzdzjxhdnh" {
				if cookie.Expires > 0 {
					tokenData.SessExpire = time.Unix(int64(cookie.Expires), 0)
					logger.Token("wyzdzjxhdnh 过期时间 (from cookie): %s", tokenData.SessExpire.Format("2006-01-02 15:04:05"))
				} else {
					tokenData.SessExpire = extractExpireTime(cookie.Value, 14*24)
				}
			}
		}
	}

	// 综合失效时间取最早的
	tokenData.ExpiresAt = tokenData.AppExpire
	if !tokenData.SessExpire.IsZero() && (tokenData.ExpiresAt.IsZero() || tokenData.SessExpire.Before(tokenData.ExpiresAt)) {
		tokenData.ExpiresAt = tokenData.SessExpire
	}

	if _, ok := tokenData.Cookies["wyzdzjxhdnh"]; !ok {
		return fmt.Errorf("解析结果中缺失核心 Token")
	}

	// 记录获取到的 Cookie 数量
	logger.Token("第 %d 次登录获取到 %d 个 Cookie", attempt, len(tokenData.Cookies))

	if err := config.SetTokenData(tokenData); err != nil {
		return fmt.Errorf("保存 Token 失败: %w", err)
	}

	logger.Token("Token 已保存，有效期至 %s", tokenData.ExpiresAt.Format("2006-01-02 15:04:05"))
	return nil
}

func (b *Browser) createContext() (context.Context, context.CancelFunc) {
	// 使用持久化的用户数据目录，保留设备信任状态，避免每次都需要人脸验证
	persistentDataDir := filepath.Join(b.chromeDataDir, "persistent_profile")
	os.MkdirAll(persistentDataDir, 0755)

	// 配置 Chrome 选项 - 使用有界面模式，方便用户观察和干预
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("headless", false), // 显示浏览器窗口，方便用户观察登录过程
		chromedp.Flag("disable-gpu", false),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-extensions", true), // 禁用扩展，减少冲突
		chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-sync", true),
		chromedp.Flag("start-maximized", false), // 不最大化
		chromedp.UserDataDir(persistentDataDir),
		chromedp.WindowSize(1200, 800), // 适中的窗口大小
	)

	// 使用 findChromePath 获取 Chrome 路径
	if chromePath, err := b.findChromePath(); err == nil {
		opts = append(opts, chromedp.ExecPath(chromePath))
	}

	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, ctxCancel := chromedp.NewContext(allocCtx,
		chromedp.WithLogf(func(format string, args ...interface{}) {
			logger.Debug("[Chrome] "+format, args...)
		}),
	)

	// 返回组合的 cancel 函数（不再删除目录，保留设备信任状态）
	cancel := func() {
		ctxCancel()
		allocCancel()
	}

	return ctx, cancel
}

func (b *Browser) tryClickLogin() chromedp.ActionFunc {
	return func(ctx context.Context) error {
		logger.Token("尝试定位一键登录按钮坐标...")

		var coords []float64
		// 获取按钮中心坐标
		err := chromedp.Evaluate(`
			(function() {
				const findBtn = () => {
					const all = document.querySelectorAll('button, a, div, span');
					// 优先找蓝色的按钮（一键登录通常是一个大按钮）
					return Array.from(all).find(el => 
						el.textContent.trim() === '一键登录' && 
						el.offsetWidth > 50 && 
						el.offsetHeight > 20
					);
				};
				const btn = findBtn();
				if (btn) {
					const rect = btn.getBoundingClientRect();
					return [rect.left + rect.width / 2, rect.top + rect.height / 2];
				}
				return null;
			})()
		`, &coords).Do(ctx)

		if err != nil || len(coords) != 2 {
			logger.Warn("脚本定位按钮坐标失败，尝试使用备用文本搜索点击")
			return chromedp.Click("//*[contains(text(), '一键登录')]", chromedp.BySearch).Do(ctx)
		}

		logger.Token("按钮定位成功: (%.2f, %.2f)，执行模拟点击", coords[0], coords[1])

		// 模拟真实的鼠标点击
		return chromedp.MouseClickXY(coords[0], coords[1]).Do(ctx)
	}
}

func (b *Browser) isZBoxRunning() bool {
	// 使用 wmic 命令检测进程，避免中文编码问题
	cmd := exec.Command("wmic", "process", "where", "name like '%zbox%' or name like '%lite%'", "get", "processid")
	output, err := cmd.Output()
	if err != nil {
		// 备用方案：检查进程列表
		cmd2 := exec.Command("powershell", "-Command", "Get-Process | Where-Object {$_.ProcessName -like '*zbox*' -or $_.ProcessName -like '*lite*'} | Select-Object -First 1")
		output2, err2 := cmd2.Output()
		if err2 != nil {
			logger.Debug("进程检测失败: %v", err2)
			return false
		}
		return len(strings.TrimSpace(string(output2))) > 0
	}
	// 检查输出是否包含进程ID（数字）
	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" && line != "ProcessId" {
			// 找到了进程ID
			return true
		}
	}
	return false
}

func extractExpireTime(jwtStr string, defaultHours int) time.Time {
	// 默认过期时间 (兜底)
	now := time.Now()
	defaultExp := now.Add(time.Duration(defaultHours) * time.Hour)

	parts := strings.Split(jwtStr, ".")
	if len(parts) < 2 {
		return defaultExp
	}

	payload, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil {
		return defaultExp
	}

	var data struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &data); err != nil || data.Exp == 0 {
		return defaultExp
	}

	return time.Unix(data.Exp, 0)
}

func truncateString(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// findChromePath 查找 Chrome 或 Edge 可执行文件路径
func (b *Browser) findChromePath() (string, error) {
	cfg := config.GetConfig()

	// 1. 优先使用用户配置的路径
	if cfg.ChromePath != "" {
		if _, err := os.Stat(cfg.ChromePath); err == nil {
			return cfg.ChromePath, nil
		}
		return "", fmt.Errorf("配置的浏览器路径不存在: %s", cfg.ChromePath)
	}

	// 2. 检查常见的 Chrome 安装路径 (Windows)
	chromePaths := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
	}

	for _, path := range chromePaths {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}

	// 3. Chrome 未找到，尝试使用 Microsoft Edge (Windows 10/11 自带)
	edgePaths := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Edge", "Application", "msedge.exe"),
	}

	for _, path := range edgePaths {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			logger.Info("Chrome 未找到，使用 Microsoft Edge 作为替代")
			return path, nil
		}
	}

	// 4. 尝试通过 where 命令查找 chrome
	cmd := exec.Command("where", "chrome")
	if output, err := cmd.Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		if len(lines) > 0 && lines[0] != "" {
			path := strings.TrimSpace(lines[0])
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
	}

	// 5. 尝试通过 where 命令查找 msedge
	cmd = exec.Command("where", "msedge")
	if output, err := cmd.Output(); err == nil {
		lines := strings.Split(strings.TrimSpace(string(output)), "\n")
		if len(lines) > 0 && lines[0] != "" {
			path := strings.TrimSpace(lines[0])
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
	}

	return "", fmt.Errorf("未找到 Chrome 或 Edge 浏览器，请安装其中一个或在配置中指定 chromePath")
}

// verifyToken 验证 Token 是否真正有效
func (b *Browser) verifyToken() error {
	logger.Token("正在验证 Token 有效性...")

	// 使用一个轻量级 API 请求来验证
	testURL := "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteCardFilterCount"
	body := []byte(`{"traceQueryChannel":"ALL_PICK_CHANNEL"}`)

	req, err := http.NewRequest("POST", testURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("创建验证请求失败: %w", err)
	}

	// 设置必要的 Headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Origin", "https://www.zt-express.com")
	req.Header.Set("Referer", "https://www.zt-express.com/")

	// 添加 Cookie
	cookieStr := config.GetCookieString()
	if cookieStr != "" {
		req.Header.Set("Cookie", cookieStr)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("验证请求失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取验证响应失败: %w", err)
	}

	// 解析响应
	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return fmt.Errorf("解析验证响应失败: %w", err)
	}

	// 检查是否返回 301（需要登录）
	if statusCode, ok := result["statusCode"].(string); ok && statusCode == "301" {
		logger.Error("Token 验证失败: 服务端返回 301，需要重新登录")
		return fmt.Errorf("服务端返回 301，Token 无效")
	}

	// 检查 status 字段
	if status, ok := result["status"].(bool); ok && !status {
		if statusCode, ok := result["statusCode"].(string); ok && statusCode == "301" {
			logger.Error("Token 验证失败: 业务返回 301")
			return fmt.Errorf("业务返回 301，Token 无效")
		}
	}

	// 检查是否有有效的业务数据
	if status, ok := result["status"].(bool); ok && status {
		logger.Token("Token 验证成功: 业务返回正常")
		return nil
	}

	// 如果响应中包含有效数据，认为验证通过
	if _, ok := result["result"]; ok {
		logger.Token("Token 验证成功: 响应包含业务数据")
		return nil
	}

	logger.Debug("Token 验证响应: %s", string(respBody))
	return nil
}
