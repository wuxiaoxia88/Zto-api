package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

// Permission 权限类型
type Permission string

const (
	PermRead  Permission = "read"
	PermWrite Permission = "write"
	PermAdmin Permission = "admin"

	// 签名时间戳有效窗口
	signatureMaxAge = 5 * time.Minute

	// API Key 长度
	apiKeyLength    = 32
	apiSecretLength = 48
)

// ApiKey API 密钥
type ApiKey struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Key         string       `json:"key"`
	Secret      string       `json:"secret"`
	Permissions []Permission `json:"permissions"`
	CreatedAt   time.Time    `json:"createdAt"`
	LastUsedAt  time.Time    `json:"lastUsedAt"`
	Enabled     bool         `json:"enabled"`
}

// ApiKeysData 持久化数据
type ApiKeysData struct {
	Keys []ApiKey `json:"keys"`
}

// AuthManager 认证管理器
type AuthManager struct {
	data     *ApiKeysData
	dataLock sync.RWMutex
	dataPath string
}

// NewAuthManager 创建认证管理器
func NewAuthManager() *AuthManager {
	cfg := config.GetConfig()
	am := &AuthManager{
		dataPath: filepath.Join(cfg.DataDir, "apikeys.json"),
	}
	am.loadData()
	return am
}

// --- API Key CRUD ---

// GenerateKey 生成新的 API Key
func (am *AuthManager) GenerateKey(name string, perms []Permission) (*ApiKey, error) {
	am.dataLock.Lock()
	defer am.dataLock.Unlock()

	key, err := generateRandomHex(apiKeyLength)
	if err != nil {
		return nil, fmt.Errorf("生成 API Key 失败: %w", err)
	}
	secret, err := generateRandomHex(apiSecretLength)
	if err != nil {
		return nil, fmt.Errorf("生成 Secret 失败: %w", err)
	}

	// 生成短 ID
	idBytes, _ := generateRandomHex(8)
	apiKey := ApiKey{
		ID:          idBytes,
		Name:        name,
		Key:         key,
		Secret:      secret,
		Permissions: perms,
		CreatedAt:   time.Now(),
		Enabled:     true,
	}

	am.data.Keys = append(am.data.Keys, apiKey)
	if err := am.saveData(); err != nil {
		return nil, err
	}

	logger.Info("[AUTH] 创建 API Key: %s (name=%s, perms=%v)", apiKey.ID, name, perms)
	return &apiKey, nil
}

// GetAllKeys 获取所有 Key (屏蔽 Secret)
func (am *AuthManager) GetAllKeys() []ApiKey {
	am.dataLock.RLock()
	defer am.dataLock.RUnlock()

	result := make([]ApiKey, len(am.data.Keys))
	for i, k := range am.data.Keys {
		result[i] = k
		result[i].Secret = "" // 不暴露 Secret
		result[i].Key = k.Key[:8] + "..." + k.Key[len(k.Key)-4:]
	}
	return result
}

// DeleteKey 删除 Key
func (am *AuthManager) DeleteKey(id string) error {
	am.dataLock.Lock()
	defer am.dataLock.Unlock()

	for i, k := range am.data.Keys {
		if k.ID == id {
			am.data.Keys = append(am.data.Keys[:i], am.data.Keys[i+1:]...)
			logger.Info("[AUTH] 删除 API Key: %s", id)
			return am.saveData()
		}
	}
	return fmt.Errorf("API Key 不存在: %s", id)
}

// ToggleKey 启用/禁用 Key
func (am *AuthManager) ToggleKey(id string, enabled bool) error {
	am.dataLock.Lock()
	defer am.dataLock.Unlock()

	for i, k := range am.data.Keys {
		if k.ID == id {
			am.data.Keys[i].Enabled = enabled
			logger.Info("[AUTH] API Key %s enabled=%v", id, enabled)
			return am.saveData()
		}
	}
	return fmt.Errorf("API Key 不存在: %s", id)
}

// --- 认证验证 ---

// ValidateAPIKey 验证 API Key
func (am *AuthManager) ValidateAPIKey(key string) (*ApiKey, error) {
	am.dataLock.RLock()
	defer am.dataLock.RUnlock()

	for i, k := range am.data.Keys {
		if k.Key == key {
			if !k.Enabled {
				return nil, fmt.Errorf("API Key 已禁用")
			}
			// 更新最后使用时间 (异步避免阻塞)
			go am.updateLastUsed(am.data.Keys[i].ID)
			return &am.data.Keys[i], nil
		}
	}
	return nil, fmt.Errorf("无效的 API Key")
}

// ValidateSignature 验证 HMAC 签名
func (am *AuthManager) ValidateSignature(r *http.Request) (*ApiKey, error) {
	sig := r.Header.Get("X-Signature")
	ts := r.Header.Get("X-Timestamp")
	keyHeader := r.Header.Get("X-API-Key")

	if sig == "" || ts == "" || keyHeader == "" {
		return nil, fmt.Errorf("缺少签名参数")
	}

	// 检查时间戳
	tsInt, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("无效的时间戳")
	}
	reqTime := time.Unix(tsInt, 0)
	if time.Since(reqTime).Abs() > signatureMaxAge {
		return nil, fmt.Errorf("签名已过期")
	}

	// 查找 Key
	apiKey, err := am.ValidateAPIKey(keyHeader)
	if err != nil {
		return nil, err
	}

	// 构造待签名字符串: timestamp + method + path
	signPayload := fmt.Sprintf("%s:%s:%s", ts, r.Method, r.URL.Path)

	// 计算 HMAC-SHA256
	mac := hmac.New(sha256.New, []byte(apiKey.Secret))
	mac.Write([]byte(signPayload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return nil, fmt.Errorf("签名验证失败")
	}

	return apiKey, nil
}

// --- HTTP 中间件 ---

// Middleware 创建认证中间件
func (am *AuthManager) Middleware(requiredPerms ...Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 检查认证是否启用
			cfg := config.GetConfig()
			if !cfg.AuthEnabled {
				next.ServeHTTP(w, r)
				return
			}

			// 检查是否有 Key
			if am.keyCount() == 0 {
				// 没有任何 Key 时跳过认证 (首次设置)
				next.ServeHTTP(w, r)
				return
			}

			// 提取 API Key
			key := r.Header.Get("X-API-Key")
			if key == "" {
				key = r.URL.Query().Get("api_key")
			}

			if key == "" {
				writeAuthError(w, http.StatusUnauthorized, "AUTH_REQUIRED", "需要 API Key 认证")
				return
			}

			// 验证 Key
			var apiKey *ApiKey
			var err error

			// 如果有签名头，使用 HMAC 验证
			if r.Header.Get("X-Signature") != "" {
				apiKey, err = am.ValidateSignature(r)
			} else {
				apiKey, err = am.ValidateAPIKey(key)
			}

			if err != nil {
				logger.Warn("[AUTH] 认证失败: %v (ip=%s)", err, r.RemoteAddr)
				writeAuthError(w, http.StatusUnauthorized, "AUTH_FAILED", err.Error())
				return
			}

			// 检查权限
			if len(requiredPerms) > 0 && !hasPermission(apiKey, requiredPerms...) {
				logger.Warn("[AUTH] 权限不足: key=%s required=%v", apiKey.ID, requiredPerms)
				writeAuthError(w, http.StatusForbidden, "PERMISSION_DENIED", "权限不足")
				return
			}

			// 在请求上下文中设置 API Key 信息
			r.Header.Set("X-Auth-Key-ID", apiKey.ID)
			r.Header.Set("X-Auth-Key-Name", apiKey.Name)

			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders 安全头中间件
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// MaxBodySize 请求体大小限制中间件
func MaxBodySize(maxMB int) func(http.Handler) http.Handler {
	if maxMB <= 0 {
		maxMB = 10 // 默认 10MB
	}
	maxBytes := int64(maxMB) * 1024 * 1024

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// --- 内部方法 ---

func (am *AuthManager) loadData() {
	am.dataLock.Lock()
	defer am.dataLock.Unlock()

	am.data = &ApiKeysData{Keys: []ApiKey{}}

	data, err := os.ReadFile(am.dataPath)
	if err != nil {
		return // 文件不存在时使用空数据
	}

	if err := json.Unmarshal(data, am.data); err != nil {
		logger.Error("[AUTH] 解析 apikeys.json 失败: %v", err)
		am.data = &ApiKeysData{Keys: []ApiKey{}}
	}
}

func (am *AuthManager) saveData() error {
	cfg := config.GetConfig()
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(am.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(am.dataPath, data, 0600) // 600 权限：更安全
}

func (am *AuthManager) updateLastUsed(id string) {
	am.dataLock.Lock()
	defer am.dataLock.Unlock()

	for i, k := range am.data.Keys {
		if k.ID == id {
			am.data.Keys[i].LastUsedAt = time.Now()
			am.saveData()
			return
		}
	}
}

func (am *AuthManager) keyCount() int {
	am.dataLock.RLock()
	defer am.dataLock.RUnlock()
	return len(am.data.Keys)
}

func hasPermission(key *ApiKey, required ...Permission) bool {
	for _, req := range required {
		found := false
		for _, p := range key.Permissions {
			if p == req || p == PermAdmin {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func generateRandomHex(length int) (string, error) {
	bytes := make([]byte, int(math.Ceil(float64(length)/2)))
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes)[:length], nil
}

func writeAuthError(w http.ResponseWriter, statusCode int, code string, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

// --- API Key 管理 HTTP Handlers ---

// HandleAPIKeys 处理 /admin/api-keys 路由
func (am *AuthManager) HandleAPIKeys(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		keys := am.GetAllKeys()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"data":    keys,
		})

	case "POST":
		var req struct {
			Name        string       `json:"name"`
			Permissions []Permission `json:"permissions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAuthError(w, http.StatusBadRequest, "INVALID_BODY", "请求体解析失败")
			return
		}
		if req.Name == "" {
			writeAuthError(w, http.StatusBadRequest, "MISSING_NAME", "名称不能为空")
			return
		}
		if len(req.Permissions) == 0 {
			req.Permissions = []Permission{PermRead}
		}

		apiKey, err := am.GenerateKey(req.Name, req.Permissions)
		if err != nil {
			writeAuthError(w, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"data":    apiKey, // 创建时返回完整 Key+Secret (唯一一次)
		})

	default:
		writeAuthError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "不支持的方法")
	}
}

// HandleAPIKeyByID 处理 /admin/api-keys/{id} 路由
func (am *AuthManager) HandleAPIKeyByID(w http.ResponseWriter, r *http.Request) {
	// 从路径提取 ID
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/admin/api-keys/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeAuthError(w, http.StatusBadRequest, "MISSING_ID", "缺少 Key ID")
		return
	}
	id := parts[0]

	switch r.Method {
	case "DELETE":
		if err := am.DeleteKey(id); err != nil {
			writeAuthError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"message": "API Key 已删除",
		})

	case "PATCH":
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAuthError(w, http.StatusBadRequest, "INVALID_BODY", "请求体解析失败")
			return
		}
		if req.Enabled != nil {
			if err := am.ToggleKey(id, *req.Enabled); err != nil {
				writeAuthError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"message": "API Key 已更新",
		})

	default:
		writeAuthError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "不支持的方法")
	}
}
