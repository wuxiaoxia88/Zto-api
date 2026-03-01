package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleDiscover(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	req := httptest.NewRequest("GET", "/api/v1/discover", nil)
	w := httptest.NewRecorder()
	s.handleDiscover(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}

	var resp APIResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}

	if !resp.Success {
		t.Error("discover 应返回 success=true")
	}

	data := resp.Data.(map[string]interface{})
	if data["name"] != "ZTO API Proxy" {
		t.Errorf("服务名称不匹配: %v", data["name"])
	}
	if data["version"] != apiVersion {
		t.Errorf("版本不匹配: %v", data["version"])
	}

	endpoints := data["endpoints"].(map[string]interface{})
	if endpoints["discover"] == nil {
		t.Error("缺少 discover 端点")
	}
	if endpoints["query"] == nil {
		t.Error("缺少 query 端点")
	}
}

func TestHandleCapabilities(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	req := httptest.NewRequest("GET", "/api/v1/capabilities", nil)
	w := httptest.NewRecorder()
	s.handleCapabilities(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}

	var resp APIResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if !resp.Success {
		t.Error("capabilities 应返回 success=true")
	}

	data := resp.Data.(map[string]interface{})
	caps := data["capabilities"].([]interface{})
	if len(caps) < 3 {
		t.Errorf("应有至少 3 个能力, 实际 %d", len(caps))
	}
}

func TestHandleQuery_MissingURL(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	body := strings.NewReader(`{"method": "POST"}`)
	req := httptest.NewRequest("POST", "/api/v1/query", body)
	w := httptest.NewRecorder()
	s.handleQuery(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("缺少 URL 应返回 400, 实际 %d", w.Code)
	}

	var resp APIResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Success {
		t.Error("应返回 success=false")
	}
	if resp.Error == nil || resp.Error.Code != "MISSING_URL" {
		t.Error("应返回 MISSING_URL 错误码")
	}
}

func TestHandleQuery_InvalidMethod(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	req := httptest.NewRequest("GET", "/api/v1/query", nil)
	w := httptest.NewRecorder()
	s.handleQuery(w, req)

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 请求应返回 405, 实际 %d", w.Code)
	}
}

func TestHandleBatch_EmptyQueries(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	body := strings.NewReader(`{"queries": []}`)
	req := httptest.NewRequest("POST", "/api/v1/batch", body)
	w := httptest.NewRecorder()
	s.handleBatch(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("空批量查询应返回 400, 实际 %d", w.Code)
	}

	var resp APIResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Error == nil || resp.Error.Code != "EMPTY_BATCH" {
		t.Error("应返回 EMPTY_BATCH 错误码")
	}
}

func TestHandleBatch_TooLarge(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	// 构造 21 个查询
	queries := make([]QueryRequest, 21)
	for i := range queries {
		queries[i] = QueryRequest{TargetURL: "http://test.com"}
	}
	bodyBytes, _ := json.Marshal(BatchRequest{Queries: queries})
	body := strings.NewReader(string(bodyBytes))

	req := httptest.NewRequest("POST", "/api/v1/batch", body)
	w := httptest.NewRecorder()
	s.handleBatch(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("超过 20 条应返回 400, 实际 %d", w.Code)
	}
}

func TestHandleOpenAPISpec(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	req := httptest.NewRequest("GET", "/api/v1/openapi.json", nil)
	w := httptest.NewRecorder()
	s.handleOpenAPISpec(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}

	var spec map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatalf("OpenAPI spec 应为有效 JSON: %v", err)
	}

	if spec["openapi"] != "3.0.3" {
		t.Errorf("OpenAPI 版本不匹配: %v", spec["openapi"])
	}

	paths := spec["paths"].(map[string]interface{})
	if paths["/api/v1/discover"] == nil {
		t.Error("OpenAPI spec 缺少 /api/v1/discover 路径")
	}
	if paths["/api/v1/query"] == nil {
		t.Error("OpenAPI spec 缺少 /api/v1/query 路径")
	}
}

func TestHandleV1Status(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	req := httptest.NewRequest("GET", "/api/v1/status", nil)
	w := httptest.NewRecorder()
	s.handleV1Status(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("期望 200, 实际 %d", w.Code)
	}

	var resp APIResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if !resp.Success {
		t.Error("v1 status 应返回 success=true")
	}

	data := resp.Data.(map[string]interface{})
	if data["version"] != apiVersion {
		t.Errorf("版本不匹配: %v", data["version"])
	}
	if data["service"] != "active" {
		t.Errorf("service 应为 active: %v", data["service"])
	}
}

func TestV1ResponseFormat(t *testing.T) {
	s := NewServer(nil, func() error { return nil })

	// 测试标准响应格式
	w := httptest.NewRecorder()
	s.v1Response(w, http.StatusOK, map[string]string{"key": "value"}, nil)

	var resp APIResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if !resp.Success {
		t.Error("200 应返回 success=true")
	}
	if resp.Meta == nil {
		t.Error("应包含 meta 字段")
	}
	if resp.Meta.Version != apiVersion {
		t.Errorf("meta.version 不匹配: %s", resp.Meta.Version)
	}

	// 测试错误响应格式
	w = httptest.NewRecorder()
	s.v1Error(w, http.StatusBadRequest, "TEST_ERROR", "测试错误", "详情")

	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Success {
		t.Error("400 应返回 success=false")
	}
	if resp.Error == nil {
		t.Fatal("应包含 error 字段")
	}
	if resp.Error.Code != "TEST_ERROR" {
		t.Errorf("error.code 不匹配: %s", resp.Error.Code)
	}
}
