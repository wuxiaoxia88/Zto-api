package health

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

// Status 健康状态
type Status string

const (
	StatusHealthy   Status = "healthy"
	StatusDegraded  Status = "degraded"
	StatusUnhealthy Status = "unhealthy"

	// 默认检测间隔
	defaultProbeInterval = 2 * time.Minute
	// 降级 → 不健康的连续失败阈值
	unhealthyThreshold = 3
	// 最大恢复重试间隔 (指数退避上限)
	maxRetryInterval = 30 * time.Minute
)

// HealthMonitor 健康监测器
type HealthMonitor struct {
	probeFunc      func() error          // 主动探测函数
	refreshFunc    func() error          // Token 刷新函数
	onStatusChange func(old, new Status) // 状态变化回调

	mu               sync.RWMutex
	status           Status
	consecutiveFails int
	lastCheck        time.Time
	lastSuccess      time.Time
	lastError        string
	probeInterval    time.Duration

	stopChan chan struct{}
	running  bool
	metrics  *Metrics
}

// Metrics 运行指标
type Metrics struct {
	mu                sync.RWMutex
	TotalProbes       int64         `json:"totalProbes"`
	SuccessProbes     int64         `json:"successProbes"`
	FailedProbes      int64         `json:"failedProbes"`
	TotalRequests     int64         `json:"totalRequests"`
	SuccessRequests   int64         `json:"successRequests"`
	FailedRequests    int64         `json:"failedRequests"`
	AutoRecoveries    int64         `json:"autoRecoveries"`
	Uptime            time.Duration `json:"uptime"`
	StartTime         time.Time     `json:"startTime"`
	AvgProbeLatencyMs int64         `json:"avgProbeLatencyMs"`
	totalProbeLatency int64
}

// HealthInfo 完整健康信息 (用于 /status API)
type HealthInfo struct {
	Status           Status   `json:"status"`
	ConsecutiveFails int      `json:"consecutiveFails"`
	LastCheck        string   `json:"lastCheck"`
	LastSuccess      string   `json:"lastSuccess"`
	LastError        string   `json:"lastError,omitempty"`
	ProbeIntervalSec int      `json:"probeIntervalSec"`
	Metrics          *Metrics `json:"metrics"`
}

// NewHealthMonitor 创建健康监测器
func NewHealthMonitor(refreshFunc func() error, onStatusChange func(old, new Status)) *HealthMonitor {
	return &HealthMonitor{
		refreshFunc:    refreshFunc,
		onStatusChange: onStatusChange,
		status:         StatusHealthy,
		probeInterval:  defaultProbeInterval,
		stopChan:       make(chan struct{}),
		metrics: &Metrics{
			StartTime: time.Now(),
		},
	}
}

// SetProbeFunc 设置探测函数 (在服务器就绪后调用)
func (hm *HealthMonitor) SetProbeFunc(fn func() error) {
	hm.mu.Lock()
	defer hm.mu.Unlock()
	hm.probeFunc = fn
}

// Start 启动监测
func (hm *HealthMonitor) Start() {
	hm.mu.Lock()
	if hm.running {
		hm.mu.Unlock()
		return
	}
	hm.running = true
	hm.mu.Unlock()

	go hm.run()
	logger.Info("[HEALTH] 健康监测器已启动 (探测间隔: %v)", hm.probeInterval)
}

// Stop 停止监测
func (hm *HealthMonitor) Stop() {
	hm.mu.Lock()
	defer hm.mu.Unlock()

	if !hm.running {
		return
	}
	close(hm.stopChan)
	hm.running = false
	logger.Info("[HEALTH] 健康监测器已停止")
}

// GetStatus 获取当前状态
func (hm *HealthMonitor) GetStatus() Status {
	hm.mu.RLock()
	defer hm.mu.RUnlock()
	return hm.status
}

// GetHealthInfo 获取完整健康信息
func (hm *HealthMonitor) GetHealthInfo() HealthInfo {
	hm.mu.RLock()
	defer hm.mu.RUnlock()

	hm.metrics.mu.RLock()
	defer hm.metrics.mu.RUnlock()

	hm.metrics.Uptime = time.Since(hm.metrics.StartTime)

	info := HealthInfo{
		Status:           hm.status,
		ConsecutiveFails: hm.consecutiveFails,
		ProbeIntervalSec: int(hm.probeInterval.Seconds()),
		Metrics:          hm.metrics,
	}

	if !hm.lastCheck.IsZero() {
		info.LastCheck = hm.lastCheck.Format(time.RFC3339)
	}
	if !hm.lastSuccess.IsZero() {
		info.LastSuccess = hm.lastSuccess.Format(time.RFC3339)
	}
	info.LastError = hm.lastError

	return info
}

// RecordRequest 记录请求 (由 proxy 调用)
func (hm *HealthMonitor) RecordRequest(success bool) {
	hm.metrics.mu.Lock()
	defer hm.metrics.mu.Unlock()

	hm.metrics.TotalRequests++
	if success {
		hm.metrics.SuccessRequests++
	} else {
		hm.metrics.FailedRequests++
	}
}

// run 主循环
func (hm *HealthMonitor) run() {
	// 启动后等待 30 秒再开始第一次探测 (给服务器启动时间)
	select {
	case <-time.After(30 * time.Second):
	case <-hm.stopChan:
		return
	}

	ticker := time.NewTicker(hm.probeInterval)
	defer ticker.Stop()

	for {
		select {
		case <-hm.stopChan:
			return
		case <-ticker.C:
			hm.probe()

			// 动态调整探测间隔
			hm.mu.RLock()
			newInterval := hm.calculateInterval()
			hm.mu.RUnlock()

			if newInterval != hm.probeInterval {
				hm.mu.Lock()
				hm.probeInterval = newInterval
				hm.mu.Unlock()
				ticker.Reset(newInterval)
				logger.Debug("[HEALTH] 探测间隔调整为: %v", newInterval)
			}
		}
	}
}

// probe 执行一次探测
func (hm *HealthMonitor) probe() {
	hm.mu.RLock()
	probeFn := hm.probeFunc
	hm.mu.RUnlock()

	if probeFn == nil {
		// 没有探测函数，使用 Token 有效性检查
		hm.probeTokenValidity()
		return
	}

	startTime := time.Now()
	err := probeFn()
	latency := time.Since(startTime).Milliseconds()

	hm.metrics.mu.Lock()
	hm.metrics.TotalProbes++
	hm.metrics.totalProbeLatency += latency
	hm.metrics.AvgProbeLatencyMs = hm.metrics.totalProbeLatency / hm.metrics.TotalProbes
	hm.metrics.mu.Unlock()

	if err != nil {
		hm.handleFailure(err)
	} else {
		hm.handleSuccess()
	}
}

// probeTokenValidity 探测 Token 有效性 (通过轻量 API 调用)
func (hm *HealthMonitor) probeTokenValidity() {
	// 先检查本地 Token 状态
	if !config.IsTokenValid() {
		hm.handleFailure(fmt.Errorf("Token 无效或已过期"))
		return
	}

	// Token 本地有效，尝试真实 API 调用验证
	token := config.GetTokenData()
	if token == nil || len(token.Cookies) == 0 {
		hm.handleFailure(fmt.Errorf("Token 数据为空"))
		return
	}

	hm.metrics.mu.Lock()
	hm.metrics.TotalProbes++
	hm.metrics.mu.Unlock()

	// 使用待办事项 API 做轻量心跳 (数据量小、响应快)
	err := hm.doLightweightProbe()
	if err != nil {
		hm.handleFailure(err)
	} else {
		hm.handleSuccess()
	}
}

// doLightweightProbe 轻量级 API 探测
func (hm *HealthMonitor) doLightweightProbe() error {
	cookieStr := config.GetCookieString()
	if cookieStr == "" {
		return fmt.Errorf("Cookie 为空")
	}

	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequest("POST",
		"https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteCardFilterCount",
		nil)
	if err != nil {
		return fmt.Errorf("创建探测请求失败: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookieStr)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Origin", "https://www.zt-express.com")
	req.Header.Set("Referer", "https://www.zt-express.com/")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("探测请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode == 301 || resp.StatusCode == 302 || resp.StatusCode == 401 || resp.StatusCode == 403 {
		return fmt.Errorf("Token 鉴权失败 (HTTP %d)", resp.StatusCode)
	}

	// 检查业务状态码
	if len(body) > 0 {
		var result map[string]interface{}
		if err := json.Unmarshal(body, &result); err == nil {
			if code, ok := result["statusCode"].(float64); ok && code == 301 {
				return fmt.Errorf("业务状态码 301: Token 已失效")
			}
		}
	}

	return nil
}

// handleSuccess 探测成功
func (hm *HealthMonitor) handleSuccess() {
	hm.mu.Lock()
	defer hm.mu.Unlock()

	hm.metrics.mu.Lock()
	hm.metrics.SuccessProbes++
	hm.metrics.mu.Unlock()

	oldStatus := hm.status
	hm.consecutiveFails = 0
	hm.lastCheck = time.Now()
	hm.lastSuccess = time.Now()
	hm.lastError = ""

	if oldStatus != StatusHealthy {
		hm.status = StatusHealthy
		logger.Info("[HEALTH] ✅ 服务已恢复正常 (之前状态: %s)", oldStatus)
		if hm.onStatusChange != nil {
			go hm.onStatusChange(oldStatus, StatusHealthy)
		}
	}
}

// handleFailure 探测失败
func (hm *HealthMonitor) handleFailure(err error) {
	hm.mu.Lock()

	hm.metrics.mu.Lock()
	hm.metrics.FailedProbes++
	hm.metrics.mu.Unlock()

	oldStatus := hm.status
	hm.consecutiveFails++
	hm.lastCheck = time.Now()
	hm.lastError = err.Error()

	if hm.consecutiveFails >= unhealthyThreshold {
		hm.status = StatusUnhealthy
	} else {
		hm.status = StatusDegraded
	}

	newStatus := hm.status
	refreshFunc := hm.refreshFunc
	fails := hm.consecutiveFails
	hm.mu.Unlock()

	logger.Warn("[HEALTH] ⚠️ 探测失败 (%d/%d): %v (状态: %s → %s)",
		fails, unhealthyThreshold, err, oldStatus, newStatus)

	if oldStatus != newStatus && hm.onStatusChange != nil {
		go hm.onStatusChange(oldStatus, newStatus)
	}

	// 不健康时自动尝试恢复
	if newStatus == StatusUnhealthy && refreshFunc != nil {
		go hm.attemptRecovery()
	}
}

// attemptRecovery 尝试自动恢复
func (hm *HealthMonitor) attemptRecovery() {
	hm.mu.RLock()
	refreshFunc := hm.refreshFunc
	fails := hm.consecutiveFails
	hm.mu.RUnlock()

	if refreshFunc == nil {
		return
	}

	// 指数退避计算等待时间
	waitTime := time.Duration(1<<uint(min(fails-unhealthyThreshold, 5))) * time.Minute
	if waitTime > maxRetryInterval {
		waitTime = maxRetryInterval
	}

	logger.Info("[HEALTH] 🔄 %v 后尝试自动恢复 (第 %d 次失败)", waitTime, fails)

	select {
	case <-time.After(waitTime):
	case <-hm.stopChan:
		return
	}

	logger.Info("[HEALTH] 🔄 执行自动恢复...")
	if err := refreshFunc(); err != nil {
		logger.Error("[HEALTH] ❌ 自动恢复失败: %v", err)
	} else {
		hm.metrics.mu.Lock()
		hm.metrics.AutoRecoveries++
		hm.metrics.mu.Unlock()
		logger.Info("[HEALTH] ✅ 自动恢复成功！")
	}
}

// calculateInterval 根据状态动态调整探测间隔
func (hm *HealthMonitor) calculateInterval() time.Duration {
	switch hm.status {
	case StatusHealthy:
		return defaultProbeInterval // 正常: 2 分钟
	case StatusDegraded:
		return 30 * time.Second // 降级: 30 秒
	case StatusUnhealthy:
		return 1 * time.Minute // 不健康: 1 分钟
	default:
		return defaultProbeInterval
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
