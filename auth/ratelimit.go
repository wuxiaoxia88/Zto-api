package auth

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateLimiter 令牌桶速率限制器
type RateLimiter struct {
	limits map[string]*clientLimiter
	mu     sync.Mutex

	// 默认限制
	perKeyLimit int           // 每个 Key 每窗口允许的请求数
	globalLimit int           // 全局每窗口允许的请求数
	windowSize  time.Duration // 窗口大小

	// 全局计数
	globalCounter *slidingWindow
}

type clientLimiter struct {
	window *slidingWindow
}

type slidingWindow struct {
	counts     []int64
	timestamps []int64
	mu         sync.Mutex
	maxCount   int
	windowMs   int64
}

// NewRateLimiter 创建速率限制器
func NewRateLimiter(perKeyPerMin, globalPerMin int) *RateLimiter {
	if perKeyPerMin <= 0 {
		perKeyPerMin = 100
	}
	if globalPerMin <= 0 {
		globalPerMin = 1000
	}

	return &RateLimiter{
		limits:        make(map[string]*clientLimiter),
		perKeyLimit:   perKeyPerMin,
		globalLimit:   globalPerMin,
		windowSize:    time.Minute,
		globalCounter: newSlidingWindow(globalPerMin, time.Minute),
	}
}

func newSlidingWindow(maxCount int, window time.Duration) *slidingWindow {
	return &slidingWindow{
		counts:     make([]int64, 0),
		timestamps: make([]int64, 0),
		maxCount:   maxCount,
		windowMs:   window.Milliseconds(),
	}
}

func (sw *slidingWindow) allow() bool {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now().UnixMilli()
	cutoff := now - sw.windowMs

	// 清除过期的记录
	validStart := 0
	for i, ts := range sw.timestamps {
		if ts > cutoff {
			validStart = i
			break
		}
		if i == len(sw.timestamps)-1 {
			validStart = len(sw.timestamps)
		}
	}
	if validStart > 0 {
		sw.timestamps = sw.timestamps[validStart:]
	}

	// 检查是否超限
	if len(sw.timestamps) >= sw.maxCount {
		return false
	}

	// 记录本次请求
	sw.timestamps = append(sw.timestamps, now)
	return true
}

func (sw *slidingWindow) remaining() int {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := time.Now().UnixMilli()
	cutoff := now - sw.windowMs

	count := 0
	for _, ts := range sw.timestamps {
		if ts > cutoff {
			count++
		}
	}

	rem := sw.maxCount - count
	if rem < 0 {
		rem = 0
	}
	return rem
}

func (sw *slidingWindow) retryAfter() time.Duration {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	if len(sw.timestamps) == 0 {
		return 0
	}

	now := time.Now().UnixMilli()
	oldest := sw.timestamps[0]
	resetAt := oldest + sw.windowMs

	if resetAt > now {
		return time.Duration(resetAt-now) * time.Millisecond
	}
	return 0
}

// getClientLimiter 获取或创建客户端限制器
func (rl *RateLimiter) getClientLimiter(key string) *clientLimiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if cl, ok := rl.limits[key]; ok {
		return cl
	}

	cl := &clientLimiter{
		window: newSlidingWindow(rl.perKeyLimit, rl.windowSize),
	}
	rl.limits[key] = cl
	return cl
}

// Middleware 速率限制中间件
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 确定客户端标识: 优先用 API Key，否则用 IP
		clientID := r.Header.Get("X-API-Key")
		if clientID == "" {
			clientID = r.RemoteAddr
		}

		// 检查全局限制
		if !rl.globalCounter.allow() {
			retryAfter := rl.globalCounter.retryAfter()
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.globalLimit))
			w.Header().Set("X-RateLimit-Remaining", "0")
			writeAuthError(w, http.StatusTooManyRequests, "RATE_LIMITED", "全局速率限制，请稍后重试")
			return
		}

		// 检查单 Key 限制
		cl := rl.getClientLimiter(clientID)
		if !cl.window.allow() {
			retryAfter := cl.window.retryAfter()
			w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())+1))
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.perKeyLimit))
			w.Header().Set("X-RateLimit-Remaining", "0")
			writeAuthError(w, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后重试")
			return
		}

		// 添加速率限制 headers
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rl.perKeyLimit))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(cl.window.remaining()))

		next.ServeHTTP(w, r)
	})
}

// Cleanup 清理过期的限制器 (定期调用)
func (rl *RateLimiter) Cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	for key, cl := range rl.limits {
		if cl.window.remaining() == cl.window.maxCount {
			delete(rl.limits, key)
		}
	}
}
