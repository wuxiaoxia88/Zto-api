package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

// ProxyRequest 代理请求结构
type ProxyRequest struct {
	URL         string            `json:"url"`
	Method      string            `json:"method"`
	Headers     map[string]string `json:"headers"`
	Body        interface{}       `json:"body"`
	ContentType string            `json:"contentType"`
}

// ProxyResponse 代理响应结构
type ProxyResponse struct {
	Success     bool        `json:"success"`
	StatusCode  int         `json:"statusCode"`
	Data        interface{} `json:"data"`
	Error       string      `json:"error,omitempty"`
	RequestTime string      `json:"requestTime"`
	Duration    int64       `json:"duration"` // 毫秒
}

// CircuitState 断路器状态
type CircuitState int

const (
	CircuitClosed   CircuitState = iota // 闭合: 正常通过
	CircuitOpen                         // 打开: 拒绝请求
	CircuitHalfOpen                     // 半开: 允许探测
)

const (
	circuitOpenThreshold = 5                // 连续 5 次失败打开断路器
	circuitResetTimeout  = 60 * time.Second // 打开 60 秒后半开
)

// Client HTTP 客户端
type Client struct {
	httpClient      *http.Client
	onNeedRefresh   func() error
	OnRequestDone   func(success bool) // 请求完成回调 (用于健康监测指标)
	refreshCooldown time.Time
	cooldownLock    sync.Mutex

	// 断路器
	circuitState  CircuitState
	circuitFails  int
	circuitOpenAt time.Time
	circuitLock   sync.Mutex
}

// NewClient 创建代理客户端
func NewClient(onNeedRefresh func() error) *Client {
	cfg := config.GetConfig()
	return &Client{
		httpClient: &http.Client{
			Timeout: time.Duration(cfg.RequestTimeout) * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:          100,
				MaxIdleConnsPerHost:   10,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		},
		onNeedRefresh: onNeedRefresh,
		circuitState:  CircuitClosed,
	}
}

// isInCooldown 检查是否在刷新冷却期内
func (c *Client) isInCooldown() bool {
	c.cooldownLock.Lock()
	defer c.cooldownLock.Unlock()
	return time.Now().Before(c.refreshCooldown)
}

// setCooldown 设置刷新冷却（遇到人脸验证等需要用户介入的情况）
func (c *Client) setCooldown(duration time.Duration) {
	c.cooldownLock.Lock()
	defer c.cooldownLock.Unlock()
	c.refreshCooldown = time.Now().Add(duration)
	logger.Warn("自动刷新已暂停 %v，请手动处理后点击「立即刷新 Token」", duration)
}

// clearCooldown 清除冷却（手动刷新成功后）
func (c *Client) clearCooldown() {
	c.cooldownLock.Lock()
	defer c.cooldownLock.Unlock()
	c.refreshCooldown = time.Time{}
}

// checkCircuit 检查断路器状态
func (c *Client) checkCircuit() bool {
	c.circuitLock.Lock()
	defer c.circuitLock.Unlock()

	switch c.circuitState {
	case CircuitClosed:
		return true
	case CircuitOpen:
		// 检查是否到了半开时间
		if time.Since(c.circuitOpenAt) > circuitResetTimeout {
			c.circuitState = CircuitHalfOpen
			logger.Info("[CIRCUIT] 断路器半开，允许探测请求")
			return true
		}
		return false
	case CircuitHalfOpen:
		return true
	}
	return true
}

// recordCircuitResult 记录断路器结果
func (c *Client) recordCircuitResult(success bool) {
	c.circuitLock.Lock()
	defer c.circuitLock.Unlock()

	if success {
		if c.circuitState == CircuitHalfOpen {
			logger.Info("[CIRCUIT] 探测成功，断路器闭合")
		}
		c.circuitState = CircuitClosed
		c.circuitFails = 0
	} else {
		c.circuitFails++
		if c.circuitFails >= circuitOpenThreshold {
			c.circuitState = CircuitOpen
			c.circuitOpenAt = time.Now()
			logger.Warn("[CIRCUIT] 连续 %d 次失败，断路器打开 (将在 %v 后半开)", c.circuitFails, circuitResetTimeout)
		}
	}
}

// getRetryDelay 指数退避计算
func getRetryDelay(attempt int, baseDelay int) time.Duration {
	delay := time.Duration(baseDelay) * time.Millisecond
	for i := 0; i < attempt; i++ {
		delay *= 2
	}
	// 上限 30 秒
	if delay > 30*time.Second {
		delay = 30 * time.Second
	}
	return delay
}

// DoRequest 执行代理请求（带指数退避重试和断路器）
func (c *Client) DoRequest(req *ProxyRequest) *ProxyResponse {
	cfg := config.GetConfig()
	startTime := time.Now()

	// 断路器检查
	if !c.checkCircuit() {
		logger.Warn("[CIRCUIT] 断路器打开中，拒绝请求: %s", truncateURL(req.URL))
		return &ProxyResponse{
			Success:     false,
			StatusCode:  503,
			Error:       "服务暂时不可用 (断路器打开)，请稍后重试",
			RequestTime: startTime.Format(time.RFC3339),
			Duration:    time.Since(startTime).Milliseconds(),
		}
	}

	var lastErr error
	var resp *ProxyResponse

	for attempt := 0; attempt <= cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			retryDelay := getRetryDelay(attempt, cfg.RetryDelay)
			logger.API("重试请求 (%d/%d, 等待 %v): %s", attempt, cfg.MaxRetries, retryDelay, truncateURL(req.URL))
			time.Sleep(retryDelay)
		}

		resp, lastErr = c.doSingleRequest(req)

		if lastErr == nil && resp.Success {
			// 检查响应体内的业务状态码（中通 API 特有：HTTP 200 但业务返回 301 表示需登录）
			needRefresh := false
			if resp.Data != nil {
				needRefresh = c.checkBusinessStatusCode(resp.Data)
			}

			if !needRefresh {
				resp.Duration = time.Since(startTime).Milliseconds()
				logger.API("%s %s -> %d (%dms)", req.Method, truncateURL(req.URL), resp.StatusCode, resp.Duration)
				c.recordCircuitResult(true)
				if c.OnRequestDone != nil {
					c.OnRequestDone(true)
				}
				return resp
			}

			// 业务状态码表示需要登录，检查是否在冷却期
			if c.isInCooldown() {
				logger.Warn("自动刷新处于冷却期，跳过本次刷新（请手动处理后点击刷新按钮）")
				break // 不再重试，直接返回失败
			}

			logger.Token("检测到业务状态码 301（需登录），尝试刷新 Token")
			if c.onNeedRefresh != nil {
				if err := c.onNeedRefresh(); err != nil {
					logger.Error("Token 刷新失败: %v", err)
					// 检测是否是人脸验证错误，设置冷却
					if strings.Contains(err.Error(), "人脸验证") {
						c.setCooldown(30 * time.Minute) // 冷却30分钟
						break                           // 不再重试
					}
				} else {
					logger.Token("Token 刷新成功，重新请求")
					c.clearCooldown() // 清除冷却
					continue
				}
			}
		}

		// 如果是 HTTP 401/403 或 301（重定向到登录），尝试刷新 Token
		if resp != nil && (resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 301) {
			// 检查是否在冷却期
			if c.isInCooldown() {
				logger.Warn("自动刷新处于冷却期，跳过本次刷新")
				break
			}

			logger.Token("检测到 HTTP 认证失败 (%d)，尝试刷新 Token", resp.StatusCode)
			if c.onNeedRefresh != nil {
				if err := c.onNeedRefresh(); err != nil {
					logger.Error("Token 刷新失败: %v", err)
					if strings.Contains(err.Error(), "人脸验证") {
						c.setCooldown(30 * time.Minute)
						break
					}
				} else {
					logger.Token("Token 刷新成功，重新请求")
					c.clearCooldown()
					continue
				}
			}
		}
	}

	// 所有重试都失败
	c.recordCircuitResult(false)
	if c.OnRequestDone != nil {
		c.OnRequestDone(false)
	}

	duration := time.Since(startTime).Milliseconds()
	if resp == nil {
		resp = &ProxyResponse{
			Success:     false,
			StatusCode:  0,
			Error:       fmt.Sprintf("请求失败: %v", lastErr),
			RequestTime: startTime.Format(time.RFC3339),
			Duration:    duration,
		}
	}

	logger.Error("请求最终失败: %s -> %s", req.URL, resp.Error)
	return resp
}

func (c *Client) doSingleRequest(req *ProxyRequest) (*ProxyResponse, error) {
	// 序列化请求体
	var bodyReader io.Reader
	if req.Body != nil {
		switch v := req.Body.(type) {
		case string:
			bodyReader = bytes.NewReader([]byte(v))
		default:
			bodyBytes, err := json.Marshal(req.Body)
			if err != nil {
				return nil, fmt.Errorf("序列化请求体失败: %w", err)
			}
			bodyReader = bytes.NewReader(bodyBytes)
		}
	}

	// 创建 HTTP 请求
	method := req.Method
	if method == "" {
		method = "GET"
	}

	httpReq, err := http.NewRequest(method, req.URL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}

	// 设置默认 headers
	ct := "application/json"
	if req.ContentType != "" {
		ct = req.ContentType
	} else if req.Headers != nil && req.Headers["Content-Type"] != "" {
		ct = req.Headers["Content-Type"]
	} else if req.Headers != nil && req.Headers["content-type"] != "" {
		ct = req.Headers["content-type"]
	}
	httpReq.Header.Set("Content-Type", ct)
	httpReq.Header.Set("Accept", "application/json, text/plain, */*")
	httpReq.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36")
	httpReq.Header.Set("Origin", "https://www.zt-express.com")
	httpReq.Header.Set("Referer", "https://www.zt-express.com/")

	// 添加自定义 headers
	for key, value := range req.Headers {
		httpReq.Header.Set(key, value)
	}

	// 添加 cookies
	cookieStr := config.GetCookieString()
	if cookieStr != "" {
		httpReq.Header.Set("Cookie", cookieStr)
	}

	// 发送请求
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	// 读取响应
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}

	// 解析响应
	var data interface{}
	if len(respBody) > 0 {
		if err := json.Unmarshal(respBody, &data); err != nil {
			// 如果不是 JSON，返回原始字符串
			data = string(respBody)
		}
	}

	success := resp.StatusCode >= 200 && resp.StatusCode < 300

	return &ProxyResponse{
		Success:     success,
		StatusCode:  resp.StatusCode,
		Data:        data,
		RequestTime: time.Now().Format(time.RFC3339),
	}, nil
}

func truncateURL(url string) string {
	if len(url) > 80 {
		return url[:80] + "..."
	}
	return url
}

// checkBusinessStatusCode 检查响应体内的业务状态码
// 中通 API 特有：HTTP 200 但返回 statusCode=301 表示需要重新登录
func (c *Client) checkBusinessStatusCode(data interface{}) bool {
	dataMap, ok := data.(map[string]interface{})
	if !ok {
		return false
	}

	// 检查顶层 statusCode
	if statusCode, ok := dataMap["statusCode"].(string); ok {
		if statusCode == "301" {
			return true
		}
	}

	// 检查 status 字段为 false 且 statusCode 为 301 的情况
	if status, ok := dataMap["status"].(bool); ok && !status {
		if statusCode, ok := dataMap["statusCode"].(string); ok && statusCode == "301" {
			return true
		}
	}

	return false
}
