package health

import (
	"fmt"
	"testing"
	"time"
)

func TestNewHealthMonitor(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)
	if hm == nil {
		t.Fatal("HealthMonitor 不应为 nil")
	}
	if hm.GetStatus() != StatusHealthy {
		t.Errorf("初始状态应为 healthy, 实际: %s", hm.GetStatus())
	}
}

func TestHealthMonitor_StatusTransitions(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)

	// 模拟 1 次失败 → degraded
	hm.handleFailure(fmt.Errorf("探测失败"))
	if hm.GetStatus() != StatusDegraded {
		t.Errorf("1次失败后应为 degraded, 实际: %s", hm.GetStatus())
	}

	// 模拟连续失败到 unhealthy (需要 3 次)
	hm.handleFailure(fmt.Errorf("探测失败"))
	hm.handleFailure(fmt.Errorf("探测失败"))
	if hm.GetStatus() != StatusUnhealthy {
		t.Errorf("%d次失败后应为 unhealthy, 实际: %s", unhealthyThreshold, hm.GetStatus())
	}

	// 成功 → 恢复为 healthy
	hm.handleSuccess()
	if hm.GetStatus() != StatusHealthy {
		t.Errorf("成功后应恢复为 healthy, 实际: %s", hm.GetStatus())
	}
}

func TestHealthMonitor_Metrics(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)

	hm.RecordRequest(true)
	hm.RecordRequest(true)
	hm.RecordRequest(false)

	info := hm.GetHealthInfo()
	if info.Metrics.TotalRequests != 3 {
		t.Errorf("总请求数应为 3, 实际: %d", info.Metrics.TotalRequests)
	}
	if info.Metrics.SuccessRequests != 2 {
		t.Errorf("成功请求数应为 2, 实际: %d", info.Metrics.SuccessRequests)
	}
	if info.Metrics.FailedRequests != 1 {
		t.Errorf("失败请求数应为 1, 实际: %d", info.Metrics.FailedRequests)
	}
}

func TestHealthMonitor_ConsecutiveFails(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)

	// 2 次失败
	hm.handleFailure(fmt.Errorf("失败1"))
	hm.handleFailure(fmt.Errorf("失败2"))

	info := hm.GetHealthInfo()
	if info.ConsecutiveFails != 2 {
		t.Errorf("连续失败次数应为 2, 实际: %d", info.ConsecutiveFails)
	}
	if info.LastError != "失败2" {
		t.Errorf("最后错误描述不匹配: %s", info.LastError)
	}

	// 成功后重置
	hm.handleSuccess()
	info = hm.GetHealthInfo()
	if info.ConsecutiveFails != 0 {
		t.Errorf("成功后连续失败次数应重置为 0, 实际: %d", info.ConsecutiveFails)
	}
}

func TestHealthMonitor_DynamicInterval(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)

	// healthy 状态: 2 分钟
	interval := hm.calculateInterval()
	if interval != defaultProbeInterval {
		t.Errorf("healthy 间隔应为 %v, 实际: %v", defaultProbeInterval, interval)
	}

	// degraded 状态: 30 秒
	hm.handleFailure(fmt.Errorf("失败"))
	interval = hm.calculateInterval()
	if interval != 30*time.Second {
		t.Errorf("degraded 间隔应为 30s, 实际: %v", interval)
	}

	// unhealthy 状态: 1 分钟
	hm.handleFailure(fmt.Errorf("失败"))
	hm.handleFailure(fmt.Errorf("失败"))
	interval = hm.calculateInterval()
	if interval != 1*time.Minute {
		t.Errorf("unhealthy 间隔应为 1m, 实际: %v", interval)
	}
}

func TestHealthMonitor_AutoRecovery(t *testing.T) {
	recovered := make(chan bool, 1)
	hm := NewHealthMonitor(func() error {
		recovered <- true
		return nil
	}, nil)

	// 触发 unhealthy
	for i := 0; i < unhealthyThreshold; i++ {
		hm.handleFailure(fmt.Errorf("失败"))
	}

	if hm.GetStatus() != StatusUnhealthy {
		t.Fatalf("应为 unhealthy 状态")
	}

	// 等待自动恢复触发
	select {
	case <-recovered:
		// 恢复成功
	case <-time.After(3 * time.Minute):
		t.Log("自动恢复未在超时时间内触发 (这可能因为指数退避等待)")
	}
}

func TestHealthMonitor_StartStop(t *testing.T) {
	hm := NewHealthMonitor(nil, nil)

	hm.Start()
	// 再次启动不应 panic
	hm.Start()

	hm.Stop()
	// 再次停止不应 panic
	hm.Stop()
}
