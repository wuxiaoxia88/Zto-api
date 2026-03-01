package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func setupTestAuth(t *testing.T) (*AuthManager, func()) {
	t.Helper()
	tmpDir := filepath.Join(os.TempDir(), "zto-auth-test")
	os.MkdirAll(tmpDir, 0755)

	am := &AuthManager{
		dataPath: filepath.Join(tmpDir, "apikeys.json"),
		data:     &ApiKeysData{Keys: []ApiKey{}},
	}

	cleanup := func() {
		os.RemoveAll(tmpDir)
	}
	return am, cleanup
}

func TestGenerateKey(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	key, err := am.GenerateKey("测试 Key", []Permission{PermRead, PermWrite})
	if err != nil {
		t.Fatalf("创建 Key 失败: %v", err)
	}

	if key.Name != "测试 Key" {
		t.Errorf("名称不匹配: %s", key.Name)
	}
	if len(key.Key) != apiKeyLength {
		t.Errorf("Key 长度错误: %d (期望 %d)", len(key.Key), apiKeyLength)
	}
	if len(key.Secret) != apiSecretLength {
		t.Errorf("Secret 长度错误: %d (期望 %d)", len(key.Secret), apiSecretLength)
	}
	if !key.Enabled {
		t.Error("新 Key 应默认启用")
	}
	if len(key.Permissions) != 2 {
		t.Errorf("权限数量错误: %d", len(key.Permissions))
	}
}

func TestValidateAPIKey(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	key, _ := am.GenerateKey("test", []Permission{PermRead})

	// 有效 Key
	result, err := am.ValidateAPIKey(key.Key)
	if err != nil {
		t.Fatalf("验证有效 Key 失败: %v", err)
	}
	if result.ID != key.ID {
		t.Errorf("Key ID 不匹配")
	}

	// 无效 Key
	_, err = am.ValidateAPIKey("invalid-key")
	if err == nil {
		t.Error("无效 Key 应返回错误")
	}

	// 禁用 Key
	am.ToggleKey(key.ID, false)
	_, err = am.ValidateAPIKey(key.Key)
	if err == nil {
		t.Error("禁用的 Key 应返回错误")
	}
}

func TestValidateSignature(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	key, _ := am.GenerateKey("签名测试", []Permission{PermRead})

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	method := "GET"
	path := "/api/v1/status"

	// 构造签名
	signPayload := fmt.Sprintf("%s:%s:%s", ts, method, path)
	mac := hmac.New(sha256.New, []byte(key.Secret))
	mac.Write([]byte(signPayload))
	sig := hex.EncodeToString(mac.Sum(nil))

	// 正确签名
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-API-Key", key.Key)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", sig)

	result, err := am.ValidateSignature(req)
	if err != nil {
		t.Fatalf("签名验证失败: %v", err)
	}
	if result.ID != key.ID {
		t.Error("签名验证结果 Key ID 不匹配")
	}

	// 过期时间戳
	oldTs := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	oldPayload := fmt.Sprintf("%s:%s:%s", oldTs, method, path)
	oldMac := hmac.New(sha256.New, []byte(key.Secret))
	oldMac.Write([]byte(oldPayload))
	oldSig := hex.EncodeToString(oldMac.Sum(nil))

	reqExpired := httptest.NewRequest(method, path, nil)
	reqExpired.Header.Set("X-API-Key", key.Key)
	reqExpired.Header.Set("X-Timestamp", oldTs)
	reqExpired.Header.Set("X-Signature", oldSig)

	_, err = am.ValidateSignature(reqExpired)
	if err == nil {
		t.Error("过期时间戳应返回错误")
	}

	// 篡改签名
	reqTampered := httptest.NewRequest(method, path, nil)
	reqTampered.Header.Set("X-API-Key", key.Key)
	reqTampered.Header.Set("X-Timestamp", ts)
	reqTampered.Header.Set("X-Signature", "tampered-signature")

	_, err = am.ValidateSignature(reqTampered)
	if err == nil {
		t.Error("篡改签名应返回错误")
	}
}

func TestPermissions(t *testing.T) {
	readKey := &ApiKey{Permissions: []Permission{PermRead}}
	adminKey := &ApiKey{Permissions: []Permission{PermAdmin}}
	writeKey := &ApiKey{Permissions: []Permission{PermRead, PermWrite}}

	if !hasPermission(readKey, PermRead) {
		t.Error("read key 应有 read 权限")
	}
	if hasPermission(readKey, PermWrite) {
		t.Error("read key 不应有 write 权限")
	}
	if !hasPermission(adminKey, PermRead) {
		t.Error("admin key 应有 read 权限 (admin 是超级权限)")
	}
	if !hasPermission(adminKey, PermWrite) {
		t.Error("admin key 应有 write 权限")
	}
	if !hasPermission(writeKey, PermRead, PermWrite) {
		t.Error("write key 应同时有 read+write 权限")
	}
}

func TestDeleteKey(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	key, _ := am.GenerateKey("to-delete", []Permission{PermRead})

	if err := am.DeleteKey(key.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}

	_, err := am.ValidateAPIKey(key.Key)
	if err == nil {
		t.Error("已删除的 Key 不应验证通过")
	}

	// 删除不存在的 Key
	if err := am.DeleteKey("nonexistent"); err == nil {
		t.Error("删除不存在的 Key 应返回错误")
	}
}

func TestMiddleware_NoAuth(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	// AuthEnabled = false 时应放行
	handler := am.Middleware(PermRead)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("认证未启用时应放行, 实际 %d", w.Code)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter(5, 100) // 每个 Key 5 请求/分钟

	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 前 5 次应成功
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("GET", "/test", nil)
		req.Header.Set("X-API-Key", "test-key")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("第 %d 次请求应成功, 实际 %d", i+1, w.Code)
		}
	}

	// 第 6 次应被限流
	req := httptest.NewRequest("GET", "/test", nil)
	req.Header.Set("X-API-Key", "test-key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("超限请求应返回 429, 实际 %d", w.Code)
	}

	if w.Header().Get("Retry-After") == "" {
		t.Error("应包含 Retry-After header")
	}
}

func TestSecurityHeaders(t *testing.T) {
	handler := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("缺少 X-Content-Type-Options header")
	}
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("缺少 X-Frame-Options header")
	}
}

func TestHandleAPIKeys_CRUD(t *testing.T) {
	am, cleanup := setupTestAuth(t)
	defer cleanup()

	// POST 创建
	body := strings.NewReader(`{"name":"Test Key","permissions":["read","write"]}`)
	req := httptest.NewRequest("POST", "/admin/api-keys", body)
	w := httptest.NewRecorder()
	am.HandleAPIKeys(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("创建 Key 失败: %d", w.Code)
	}

	var createResp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &createResp)
	data := createResp["data"].(map[string]interface{})
	if data["key"] == nil || data["secret"] == nil {
		t.Error("创建响应应包含 key 和 secret")
	}

	// GET 列表
	req = httptest.NewRequest("GET", "/admin/api-keys", nil)
	w = httptest.NewRecorder()
	am.HandleAPIKeys(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("获取 Key 列表失败: %d", w.Code)
	}

	var listResp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &listResp)
	keys := listResp["data"].([]interface{})
	if len(keys) != 1 {
		t.Errorf("应有 1 个 Key, 实际 %d", len(keys))
	}

	// 验证 Secret 被屏蔽
	keyObj := keys[0].(map[string]interface{})
	if keyObj["secret"] != "" {
		t.Error("列表中不应暴露 Secret")
	}
}
