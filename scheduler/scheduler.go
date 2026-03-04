package scheduler

import (
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

const (
	// 工作时间范围 (6:00 - 22:00)
	workStartHour = 6
	workEndHour   = 22

	// 检测频率
	workCheckInterval    = 1 * time.Minute // 工作时间：每 1 分钟
	nonWorkCheckInterval = 5 * time.Minute // 非工作时间：每 5 分钟
)

// getPreRefreshMinutes 获取预刷新提前量（从配置读取）
func getPreRefreshMinutes() int {
	cfg := config.GetConfig()
	if cfg.PreRefreshMinutes > 0 {
		return cfg.PreRefreshMinutes
	}
	return 10 // 默认 10 分钟
}

// Scheduler 定时任务调度器
type Scheduler struct {
	refreshFunc   func() error
	stopChan      chan struct{}
	running       bool
	currentTicker *time.Ticker
	lastInterval  time.Duration
}

// NewScheduler 创建调度器
func NewScheduler(refreshFunc func() error) *Scheduler {
	return &Scheduler{
		refreshFunc: refreshFunc,
		stopChan:    make(chan struct{}),
	}
}

// Start 启动调度器
func (s *Scheduler) Start() {
	if s.running {
		return
	}
	s.running = true

	go s.run()
	logger.Info("定时任务调度器已启动")
}

// Stop 停止调度器
func (s *Scheduler) Stop() {
	if !s.running {
		return
	}
	close(s.stopChan)
	s.running = false
	if s.currentTicker != nil {
		s.currentTicker.Stop()
	}
	logger.Info("定时任务调度器已停止")
}

// isWorkingHours 判断是否为工作时间
func isWorkingHours(hour int) bool {
	return hour >= workStartHour && hour < workEndHour
}

// getCheckInterval 根据当前时间获取检测间隔
func getCheckInterval(now time.Time) time.Duration {
	if isWorkingHours(now.Hour()) {
		return workCheckInterval
	}
	return nonWorkCheckInterval
}

func (s *Scheduler) run() {
	// 初始化 ticker
	now := time.Now()
	interval := getCheckInterval(now)
	s.currentTicker = time.NewTicker(interval)
	s.lastInterval = interval
	logger.Debug("调度器启动，当前检测间隔: %v", interval)

	for {
		select {
		case <-s.stopChan:
			return
		case now := <-s.currentTicker.C:
			// 检查是否需要调整检测频率
			newInterval := getCheckInterval(now)
			if newInterval != s.lastInterval {
				s.currentTicker.Reset(newInterval)
				s.lastInterval = newInterval
				logger.Debug("检测间隔已调整为: %v (当前时间: %02d:%02d)", newInterval, now.Hour(), now.Minute())
			}

			s.checkAndExecute(now)
		}
	}
}

func (s *Scheduler) checkAndExecute(now time.Time) {
	hour := now.Hour()
	minute := now.Minute()

	// 1. 凌晨 00:05 强制全面刷新 (常规维护)
	if hour == 0 && minute == 5 {
		logger.Token("执行凌晨定时刷新任务")
		if err := s.refreshFunc(); err != nil {
			logger.Error("凌晨定时刷新失败: %v", err)
		}
		return
	}

	// 2. 智能预刷新：基于应用授权 (AppExpire) 检查
	token := config.GetTokenData()
	if token == nil {
		return
	}

	// 获取预刷新提前量
	preRefreshMins := getPreRefreshMinutes()
	preRefreshDuration := time.Duration(preRefreshMins) * time.Minute

	// 优先检查应用授权过期时间 (wyandyy, 通常 10h)
	if !token.AppExpire.IsZero() {
		timeLeft := time.Until(token.AppExpire)
		if timeLeft > 0 && timeLeft < preRefreshDuration {
			logger.Token("检测到应用授权即将失效 (剩余 %v，阈值 %d 分钟)，执行提前刷新", timeLeft.Round(time.Second), preRefreshMins)
			if err := s.refreshFunc(); err != nil {
				logger.Error("应用授权预刷新失败: %v", err)
			}
			return
		}
	}

	// 备用检查：综合失效时间 (ExpiresAt)
	if !token.ExpiresAt.IsZero() {
		timeLeft := time.Until(token.ExpiresAt)
		if timeLeft > 0 && timeLeft < preRefreshDuration {
			logger.Token("检测到 Token 即将失效 (剩余 %v，阈值 %d 分钟)，执行提前刷新", timeLeft.Round(time.Second), preRefreshMins)
			if err := s.refreshFunc(); err != nil {
				logger.Error("Token 预刷新失败: %v", err)
			}
			return
		}
	}
}

// TriggerRefresh 手动触发刷新
func (s *Scheduler) TriggerRefresh() error {
	logger.Token("手动触发 Token 刷新")
	return s.refreshFunc()
}
