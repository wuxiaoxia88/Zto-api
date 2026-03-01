package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config 应用配置
type Config struct {
	Port              int    `json:"port"`
	ChromePath        string `json:"chromePath"`
	DataDir           string `json:"dataDir"`
	LoginURL          string `json:"loginUrl"`
	RefreshTime       string `json:"refreshTime"`       // 凌晨刷新时间 "00:05"
	PreRefreshMinutes int    `json:"preRefreshMinutes"` // 预刷新提前量（分钟）
	MaxRetries        int    `json:"maxRetries"`
	RetryDelay        int    `json:"retryDelay"`     // 毫秒
	RequestTimeout    int    `json:"requestTimeout"` // 秒

	// 安全配置
	AuthEnabled      bool `json:"authEnabled"`      // 是否启用 API 认证
	RateLimitPerMin  int  `json:"rateLimitPerMin"`  // 每 Key 每分钟请求限制
	MaxRequestBodyMB int  `json:"maxRequestBodyMB"` // 最大请求体大小 (MB)
}

// TokenData Token 存储结构
type TokenData struct {
	Cookies     map[string]string `json:"cookies"`
	LastRefresh time.Time         `json:"lastRefresh"`
	ExpiresAt   time.Time         `json:"expiresAt"`  // 综合失效时间 (最早的那个)
	AppExpire   time.Time         `json:"appExpire"`  // wyandyy 失效时间 (10h)
	SessExpire  time.Time         `json:"sessExpire"` // wyzdzjxhdnh 失效时间 (14d)
}

// SavedCurl 保存的 cURL 配置
type SavedCurl struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Remark      string            `json:"remark"`
	URL         string            `json:"url"`
	Method      string            `json:"method"`
	Headers     map[string]string `json:"headers"`
	Body        string            `json:"body"`
	ContentType string            `json:"contentType"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// CurlsData cURL 收藏数据
type CurlsData struct {
	Curls []SavedCurl `json:"curls"`
}

var (
	cfg     *Config
	cfgOnce sync.Once
	cfgLock sync.RWMutex

	tokenData *TokenData
	tokenLock sync.RWMutex
)

// DefaultConfig 返回默认配置
func DefaultConfig() *Config {
	return &Config{
		Port:              8765,
		ChromePath:        "", // 自动检测
		DataDir:           getDefaultDataDir(),
		LoginURL:          "https://www.zt-express.com",
		RefreshTime:       "00:05",
		PreRefreshMinutes: 10, // 默认提前 10 分钟刷新
		MaxRetries:        3,
		RetryDelay:        1000,
		RequestTimeout:    30,
		AuthEnabled:       false, // 默认关闭认证（兼容现有部署）
		RateLimitPerMin:   100,   // 默认每 Key 100 请求/分钟
		MaxRequestBodyMB:  10,    // 默认 10MB
	}
}

func getDefaultDataDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		appData = "."
	}
	return filepath.Join(appData, "zto-api-proxy")
}

// GetConfig 获取配置（单例）
func GetConfig() *Config {
	cfgOnce.Do(func() {
		cfg = DefaultConfig()
		loadConfig()
	})
	cfgLock.RLock()
	defer cfgLock.RUnlock()
	return cfg
}

func loadConfig() {
	configPath := filepath.Join(cfg.DataDir, "config.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return // 使用默认配置
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		// 配置解析失败时使用默认值，避免静默忽略错误
		fmt.Fprintf(os.Stderr, "配置解析失败，使用默认配置: %v\n", err)
	}
}

// SaveConfig 保存配置
func SaveConfig() error {
	cfgLock.RLock()
	defer cfgLock.RUnlock()

	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}

	configPath := filepath.Join(cfg.DataDir, "config.json")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, data, 0644)
}

// SetCustomConfig 更新并保存配置
func SetCustomConfig(newCfg *Config) error {
	cfgLock.Lock()
	defer cfgLock.Unlock()

	cfg.Port = newCfg.Port
	cfg.RefreshTime = newCfg.RefreshTime
	cfg.MaxRetries = newCfg.MaxRetries
	if newCfg.PreRefreshMinutes > 0 {
		cfg.PreRefreshMinutes = newCfg.PreRefreshMinutes
	}

	// 安全配置
	cfg.AuthEnabled = newCfg.AuthEnabled
	if newCfg.RateLimitPerMin > 0 {
		cfg.RateLimitPerMin = newCfg.RateLimitPerMin
	}
	if newCfg.MaxRequestBodyMB > 0 {
		cfg.MaxRequestBodyMB = newCfg.MaxRequestBodyMB
	}

	// 保存到文件
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}
	configPath := filepath.Join(cfg.DataDir, "config.json")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, data, 0644)
}

// GetTokenData 获取 Token 数据
func GetTokenData() *TokenData {
	tokenLock.RLock()
	defer tokenLock.RUnlock()

	if tokenData == nil {
		loadTokenData()
	}
	return tokenData
}

// SetTokenData 设置并保存 Token 数据
func SetTokenData(data *TokenData) error {
	tokenLock.Lock()
	defer tokenLock.Unlock()

	tokenData = data
	return saveTokenData()
}

func loadTokenData() {
	cfg := GetConfig()
	tokenPath := filepath.Join(cfg.DataDir, "token.json")
	data, err := os.ReadFile(tokenPath)
	if err != nil {
		tokenData = &TokenData{
			Cookies: make(map[string]string),
		}
		return
	}
	tokenData = &TokenData{}
	json.Unmarshal(data, tokenData)
	if tokenData.Cookies == nil {
		tokenData.Cookies = make(map[string]string)
	}
}

func saveTokenData() error {
	cfg := GetConfig()
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}

	tokenPath := filepath.Join(cfg.DataDir, "token.json")
	data, err := json.MarshalIndent(tokenData, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(tokenPath, data, 0644)
}

// IsTokenValid 检查 Token 是否有效
func IsTokenValid() bool {
	token := GetTokenData()
	if token == nil || len(token.Cookies) == 0 {
		return false
	}

	// 检查是否有必需的 cookies
	if _, ok := token.Cookies["wyzdzjxhdnh"]; !ok {
		return false
	}

	// 检查是否过期
	if token.ExpiresAt.IsZero() {
		return false
	}

	return time.Now().Before(token.ExpiresAt)
}

// GetCookieString 获取 Cookie 字符串
func GetCookieString() string {
	token := GetTokenData()
	if token == nil {
		return ""
	}

	result := ""
	for name, value := range token.Cookies {
		if result != "" {
			result += "; "
		}
		result += name + "=" + value
	}
	return result
}

// ========== cURL 收藏管理 ==========

var (
	curlsData *CurlsData
	curlsLock sync.RWMutex
)

// GetCurlsData 获取所有保存的 cURL
func GetCurlsData() *CurlsData {
	curlsLock.RLock()
	defer curlsLock.RUnlock()

	if curlsData == nil {
		loadCurlsData()
	}
	return curlsData
}

func loadCurlsData() {
	cfg := GetConfig()
	curlsPath := filepath.Join(cfg.DataDir, "curls.json")
	data, err := os.ReadFile(curlsPath)
	if err != nil {
		curlsData = &CurlsData{
			Curls: []SavedCurl{},
		}
		return
	}
	curlsData = &CurlsData{}
	json.Unmarshal(data, curlsData)
	if curlsData.Curls == nil {
		curlsData.Curls = []SavedCurl{}
	}
}

func saveCurlsData() error {
	cfg := GetConfig()
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}

	curlsPath := filepath.Join(cfg.DataDir, "curls.json")
	data, err := json.MarshalIndent(curlsData, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(curlsPath, data, 0644)
}

// AddCurl 添加新的 cURL 收藏
func AddCurl(curl *SavedCurl) error {
	curlsLock.Lock()
	defer curlsLock.Unlock()

	if curlsData == nil {
		loadCurlsData()
	}

	curl.CreatedAt = time.Now()
	curl.UpdatedAt = time.Now()
	curlsData.Curls = append(curlsData.Curls, *curl)
	return saveCurlsData()
}

// UpdateCurl 更新 cURL 收藏
func UpdateCurl(id string, curl *SavedCurl) error {
	curlsLock.Lock()
	defer curlsLock.Unlock()

	if curlsData == nil {
		loadCurlsData()
	}

	for i, c := range curlsData.Curls {
		if c.ID == id {
			curl.ID = id
			curl.CreatedAt = c.CreatedAt
			curl.UpdatedAt = time.Now()
			curlsData.Curls[i] = *curl
			return saveCurlsData()
		}
	}
	return nil
}

// DeleteCurl 删除 cURL 收藏
func DeleteCurl(id string) error {
	curlsLock.Lock()
	defer curlsLock.Unlock()

	if curlsData == nil {
		loadCurlsData()
	}

	for i, c := range curlsData.Curls {
		if c.ID == id {
			curlsData.Curls = append(curlsData.Curls[:i], curlsData.Curls[i+1:]...)
			return saveCurlsData()
		}
	}
	return nil
}

// GetCurlByID 根据 ID 获取 cURL
func GetCurlByID(id string) *SavedCurl {
	curlsLock.RLock()
	defer curlsLock.RUnlock()

	if curlsData == nil {
		loadCurlsData()
	}

	for _, c := range curlsData.Curls {
		if c.ID == id {
			return &c
		}
	}
	return nil
}
