package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/proxy"
	"zto-api-proxy/query"
)

const apiVersion = "3.0.0"

// APIResponse 标准化 API 响应
type APIResponse struct {
	Success bool        `json:"success"`
	Data    interface{} `json:"data,omitempty"`
	Meta    *APIMeta    `json:"meta,omitempty"`
	Error   *APIError   `json:"error,omitempty"`
}

// APIMeta 响应元数据
type APIMeta struct {
	RequestID string `json:"requestId"`
	Duration  int64  `json:"durationMs"`
	Timestamp string `json:"timestamp"`
	Version   string `json:"version"`
}

// APIError 标准化错误 (RFC 7807)
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

// QueryRequest 通用查询请求
type QueryRequest struct {
	TargetURL string            `json:"targetUrl"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      interface{}       `json:"body,omitempty"`
	Timeout   int               `json:"timeout,omitempty"` // 秒
}

// BatchRequest 批量查询请求
type BatchRequest struct {
	Queries []QueryRequest `json:"queries"`
}

// BatchResponseItem 批量查询响应项
type BatchResponseItem struct {
	Index      int         `json:"index"`
	Success    bool        `json:"success"`
	StatusCode int         `json:"statusCode"`
	Data       interface{} `json:"data,omitempty"`
	Error      string      `json:"error,omitempty"`
	Duration   int64       `json:"durationMs"`
}

// RegisterV1Routes 注册 v1 API 路由
func (s *Server) RegisterV1Routes(mux *http.ServeMux, readAuth, writeAuth func(http.Handler) http.Handler) {
	// 公开
	mux.HandleFunc("/api/v1/discover", s.handleDiscover)
	mux.HandleFunc("/api/v1/openapi.json", s.handleOpenAPISpec)
	mux.HandleFunc("/api/v1/docs", s.handleAPIDocs)

	// 需认证
	mux.Handle("/api/v1/capabilities", readAuth(http.HandlerFunc(s.handleCapabilities)))
	mux.Handle("/api/v1/status", readAuth(http.HandlerFunc(s.handleV1Status)))
	mux.Handle("/api/v1/query", writeAuth(http.HandlerFunc(s.handleQuery)))
	mux.Handle("/api/v1/batch", writeAuth(http.HandlerFunc(s.handleBatch)))

	// 查询模板
	mux.Handle("/api/v1/templates", readAuth(http.HandlerFunc(s.handleTemplates)))
	mux.Handle("/api/v1/templates/", readAuth(http.HandlerFunc(s.handleTemplateByID)))

	// 导出任务
	mux.Handle("/api/v1/tasks", readAuth(http.HandlerFunc(s.handleTasks)))
	mux.Handle("/api/v1/tasks/", readAuth(http.HandlerFunc(s.handleTaskByID)))
}

// --- 服务发现 ---

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	cfg := config.GetConfig()
	s.v1Response(w, http.StatusOK, map[string]interface{}{
		"name":        "ZTO API Proxy",
		"description": "中通快递 API 代理服务 - 提供订单查询、轨迹跟踪、数据导出等功能",
		"version":     apiVersion,
		"endpoints": map[string]string{
			"discover":     "/api/v1/discover",
			"capabilities": "/api/v1/capabilities",
			"status":       "/api/v1/status",
			"query":        "/api/v1/query",
			"batch":        "/api/v1/batch",
			"templates":    "/api/v1/templates",
			"tasks":        "/api/v1/tasks",
			"openapi":      "/api/v1/openapi.json",
			"health":       "/health",
			"metrics":      "/metrics",
		},
		"authentication": map[string]interface{}{
			"type":    "api_key",
			"header":  "X-API-Key",
			"enabled": cfg.AuthEnabled,
		},
		"protocol": "rest",
	}, nil)
}

// --- 能力声明 ---

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	s.v1Response(w, http.StatusOK, map[string]interface{}{
		"capabilities": []map[string]interface{}{
			{
				"name":          "order_query",
				"description":   "查询预约单列表 (支持日期、站点、业务员筛选)",
				"method":        "POST",
				"predefinedUrl": "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteOrderTraceList",
				"parameters": []map[string]string{
					{"name": "startTime", "type": "datetime", "description": "开始时间 (YYYY-MM-DD HH:mm:ss)"},
					{"name": "endTime", "type": "datetime", "description": "结束时间"},
					{"name": "pageNum", "type": "integer", "description": "页码"},
					{"name": "pageSize", "type": "integer", "description": "每页数量"},
					{"name": "searchSiteCodeList", "type": "array", "description": "站点编码列表"},
					{"name": "searchEmpCodeList", "type": "array", "description": "业务员编码列表"},
				},
			},
			{
				"name":          "todo_count",
				"description":   "获取待办事项统计",
				"method":        "POST",
				"predefinedUrl": "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteCardFilterCount",
				"parameters":    []map[string]string{},
			},
			{
				"name":          "province_report",
				"description":   "省区预约单质量报表",
				"method":        "POST",
				"predefinedUrl": "https://orderapi.zt-express.com/opsApi/zjProvinceReport/queryZjPreOrderReport",
				"parameters": []map[string]string{
					{"name": "startTime", "type": "date", "description": "日期 (YYYY-MM-DD)"},
					{"name": "endTime", "type": "date", "description": "日期"},
					{"name": "pageSize", "type": "integer", "description": "每页数量"},
					{"name": "pageIndex", "type": "integer", "description": "页码"},
				},
			},
			{
				"name":          "generic_proxy",
				"description":   "通用 API 代理 (支持任意中通 API URL)",
				"method":        "POST",
				"predefinedUrl": "",
				"parameters": []map[string]string{
					{"name": "targetUrl", "type": "string", "description": "目标 API URL (必填)"},
					{"name": "method", "type": "string", "description": "HTTP 方法 (GET/POST)"},
					{"name": "body", "type": "object", "description": "请求体"},
				},
			},
		},
	}, nil)
}

// --- 通用查询 ---

func (s *Server) handleQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		s.v1Error(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 POST 方法", "")
		return
	}

	var req QueryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.v1Error(w, http.StatusBadRequest, "INVALID_REQUEST", "请求体解析失败", err.Error())
		return
	}

	if req.TargetURL == "" {
		s.v1Error(w, http.StatusBadRequest, "MISSING_URL", "targetUrl 是必需的", "")
		return
	}

	if req.Method == "" {
		req.Method = "POST"
	}

	startTime := time.Now()

	proxyReq := &proxy.ProxyRequest{
		URL:     req.TargetURL,
		Method:  req.Method,
		Headers: req.Headers,
		Body:    req.Body,
	}

	resp := s.proxyClient.DoRequest(proxyReq)
	duration := time.Since(startTime).Milliseconds()

	s.addHistory(req.Method, req.TargetURL, resp.StatusCode, duration)

	if !resp.Success {
		s.v1Error(w, resp.StatusCode, "PROXY_ERROR", resp.Error, "")
		return
	}

	// 检查业务状态码
	s.v1Response(w, http.StatusOK, resp.Data, &APIMeta{
		RequestID: fmt.Sprintf("%d", time.Now().UnixNano()),
		Duration:  duration,
		Timestamp: time.Now().Format(time.RFC3339),
		Version:   apiVersion,
	})
}

// --- 批量查询 ---

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		s.v1Error(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 POST 方法", "")
		return
	}

	var batchReq BatchRequest
	if err := json.NewDecoder(r.Body).Decode(&batchReq); err != nil {
		s.v1Error(w, http.StatusBadRequest, "INVALID_REQUEST", "请求体解析失败", err.Error())
		return
	}

	if len(batchReq.Queries) == 0 {
		s.v1Error(w, http.StatusBadRequest, "EMPTY_BATCH", "批量查询列表不能为空", "")
		return
	}

	if len(batchReq.Queries) > 20 {
		s.v1Error(w, http.StatusBadRequest, "BATCH_TOO_LARGE", "批量查询最多 20 条", "")
		return
	}

	startTime := time.Now()
	results := make([]BatchResponseItem, len(batchReq.Queries))

	for i, q := range batchReq.Queries {
		if q.TargetURL == "" {
			results[i] = BatchResponseItem{
				Index:   i,
				Success: false,
				Error:   "targetUrl 是必需的",
			}
			continue
		}

		if q.Method == "" {
			q.Method = "POST"
		}

		qStart := time.Now()
		proxyReq := &proxy.ProxyRequest{
			URL:     q.TargetURL,
			Method:  q.Method,
			Headers: q.Headers,
			Body:    q.Body,
		}

		resp := s.proxyClient.DoRequest(proxyReq)
		qDuration := time.Since(qStart).Milliseconds()

		s.addHistory(q.Method, q.TargetURL, resp.StatusCode, qDuration)

		results[i] = BatchResponseItem{
			Index:      i,
			Success:    resp.Success,
			StatusCode: resp.StatusCode,
			Data:       resp.Data,
			Duration:   qDuration,
		}
		if !resp.Success {
			results[i].Error = resp.Error
		}
	}

	totalDuration := time.Since(startTime).Milliseconds()

	s.v1Response(w, http.StatusOK, map[string]interface{}{
		"results": results,
		"total":   len(results),
	}, &APIMeta{
		RequestID: fmt.Sprintf("%d", time.Now().UnixNano()),
		Duration:  totalDuration,
		Timestamp: time.Now().Format(time.RFC3339),
		Version:   apiVersion,
	})
}

// --- 增强状态 ---

func (s *Server) handleV1Status(w http.ResponseWriter, r *http.Request) {
	token := config.GetTokenData()
	cfg := config.GetConfig()

	statusData := map[string]interface{}{
		"service":     "active",
		"version":     apiVersion,
		"port":        cfg.Port,
		"tokenValid":  config.IsTokenValid(),
		"authEnabled": cfg.AuthEnabled,
	}

	if token != nil {
		if !token.ExpiresAt.IsZero() {
			statusData["tokenExpiresAt"] = token.ExpiresAt.Format(time.RFC3339)
			statusData["tokenExpiresIn"] = int(time.Until(token.ExpiresAt).Seconds())
		}
		if !token.LastRefresh.IsZero() {
			statusData["lastRefresh"] = token.LastRefresh.Format(time.RFC3339)
		}
	}

	if s.healthMonitor != nil {
		statusData["health"] = s.healthMonitor.GetHealthInfo()
	}

	s.v1Response(w, http.StatusOK, statusData, nil)
}

// --- OpenAPI Spec ---

func (s *Server) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	cfg := config.GetConfig()

	spec := map[string]interface{}{
		"openapi": "3.0.3",
		"info": map[string]interface{}{
			"title":       "ZTO API Proxy",
			"description": "中通快递 API 代理服务 - 提供订单查询、轨迹跟踪、数据导出等功能",
			"version":     apiVersion,
		},
		"servers": []map[string]string{
			{"url": fmt.Sprintf("http://localhost:%d", cfg.Port), "description": "本地服务"},
		},
		"paths": map[string]interface{}{
			"/api/v1/discover": map[string]interface{}{
				"get": map[string]interface{}{
					"summary":     "服务发现",
					"description": "返回服务描述、版本、可用端点列表",
					"tags":        []string{"Discovery"},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "服务信息"},
					},
				},
			},
			"/api/v1/capabilities": map[string]interface{}{
				"get": map[string]interface{}{
					"summary":     "能力声明",
					"description": "返回可用的查询类型和参数",
					"tags":        []string{"Discovery"},
					"security":    []map[string][]string{{"ApiKeyAuth": {}}},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "能力列表"},
					},
				},
			},
			"/api/v1/query": map[string]interface{}{
				"post": map[string]interface{}{
					"summary":     "通用查询",
					"description": "通过结构化参数查询任意中通 API",
					"tags":        []string{"Query"},
					"security":    []map[string][]string{{"ApiKeyAuth": {}}},
					"requestBody": map[string]interface{}{
						"required": true,
						"content": map[string]interface{}{
							"application/json": map[string]interface{}{
								"schema": map[string]interface{}{
									"type":     "object",
									"required": []string{"targetUrl"},
									"properties": map[string]interface{}{
										"targetUrl": map[string]string{"type": "string", "description": "目标 API URL"},
										"method":    map[string]string{"type": "string", "description": "HTTP 方法 (默认 POST)"},
										"headers":   map[string]string{"type": "object", "description": "自定义请求头"},
										"body":      map[string]string{"type": "object", "description": "请求体"},
									},
								},
							},
						},
					},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "查询结果"},
						"400": map[string]string{"description": "请求参数错误"},
						"401": map[string]string{"description": "认证失败"},
					},
				},
			},
			"/api/v1/batch": map[string]interface{}{
				"post": map[string]interface{}{
					"summary":     "批量查询",
					"description": "批量执行多个查询 (最多 20 条)",
					"tags":        []string{"Query"},
					"security":    []map[string][]string{{"ApiKeyAuth": {}}},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "批量查询结果"},
					},
				},
			},
			"/api/v1/status": map[string]interface{}{
				"get": map[string]interface{}{
					"summary":     "服务状态",
					"description": "返回服务健康状态、Token 有效性、运行指标",
					"tags":        []string{"Status"},
					"security":    []map[string][]string{{"ApiKeyAuth": {}}},
					"responses": map[string]interface{}{
						"200": map[string]string{"description": "状态信息"},
					},
				},
			},
		},
		"components": map[string]interface{}{
			"securitySchemes": map[string]interface{}{
				"ApiKeyAuth": map[string]interface{}{
					"type": "apiKey",
					"in":   "header",
					"name": "X-API-Key",
				},
			},
		},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	json.NewEncoder(w).Encode(spec)
}

// --- 响应辅助 ---

func (s *Server) v1Response(w http.ResponseWriter, statusCode int, data interface{}, meta *APIMeta) {
	if meta == nil {
		meta = &APIMeta{
			Timestamp: time.Now().Format(time.RFC3339),
			Version:   apiVersion,
		}
	}

	resp := APIResponse{
		Success: statusCode >= 200 && statusCode < 300,
		Data:    data,
		Meta:    meta,
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(resp)
}

func (s *Server) v1Error(w http.ResponseWriter, statusCode int, code, message, details string) {
	if statusCode == 0 {
		statusCode = http.StatusInternalServerError
	}

	resp := APIResponse{
		Success: false,
		Error: &APIError{
			Code:    code,
			Message: message,
			Details: details,
		},
		Meta: &APIMeta{
			Timestamp: time.Now().Format(time.RFC3339),
			Version:   apiVersion,
		},
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	json.NewEncoder(w).Encode(resp)
}

// Ensure strings import is used
var _ = strings.TrimPrefix

// --- 查询模板 CRUD ---

func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		templates := s.templateStore.GetAll()
		s.v1Response(w, http.StatusOK, templates, nil)

	case "POST":
		var tmpl query.QueryTemplate
		if err := json.NewDecoder(r.Body).Decode(&tmpl); err != nil {
			s.v1Error(w, http.StatusBadRequest, "INVALID_REQUEST", "请求体解析失败", err.Error())
			return
		}
		if tmpl.Name == "" || tmpl.TargetURL == "" {
			s.v1Error(w, http.StatusBadRequest, "MISSING_FIELDS", "name 和 targetUrl 是必需的", "")
			return
		}
		if err := s.templateStore.Add(&tmpl); err != nil {
			s.v1Error(w, http.StatusInternalServerError, "SAVE_FAILED", "保存失败", err.Error())
			return
		}
		s.v1Response(w, http.StatusOK, tmpl, nil)

	default:
		s.v1Error(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET/POST", "")
	}
}

func (s *Server) handleTemplateByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/templates/")
	if id == "" {
		s.v1Error(w, http.StatusBadRequest, "MISSING_ID", "缺少模板 ID", "")
		return
	}

	switch r.Method {
	case "GET":
		tmpl := s.templateStore.GetByID(id)
		if tmpl == nil {
			s.v1Error(w, http.StatusNotFound, "NOT_FOUND", "模板不存在", "")
			return
		}
		s.v1Response(w, http.StatusOK, tmpl, nil)

	case "PUT":
		var tmpl query.QueryTemplate
		if err := json.NewDecoder(r.Body).Decode(&tmpl); err != nil {
			s.v1Error(w, http.StatusBadRequest, "INVALID_REQUEST", "请求体解析失败", err.Error())
			return
		}
		if err := s.templateStore.Update(id, &tmpl); err != nil {
			s.v1Error(w, http.StatusNotFound, "NOT_FOUND", err.Error(), "")
			return
		}
		s.v1Response(w, http.StatusOK, map[string]string{"message": "更新成功"}, nil)

	case "DELETE":
		if err := s.templateStore.Delete(id); err != nil {
			s.v1Error(w, http.StatusNotFound, "NOT_FOUND", err.Error(), "")
			return
		}
		s.v1Response(w, http.StatusOK, map[string]string{"message": "删除成功"}, nil)

	default:
		s.v1Error(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET/PUT/DELETE", "")
	}
}

// --- 导出任务 ---

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		tasks := s.taskQueue.GetAllTasks()
		s.v1Response(w, http.StatusOK, tasks, nil)
	default:
		s.v1Error(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "只支持 GET", "")
	}
}

func (s *Server) handleTaskByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/tasks/")
	if id == "" {
		s.v1Error(w, http.StatusBadRequest, "MISSING_ID", "缺少任务 ID", "")
		return
	}

	task := s.taskQueue.GetTask(id)
	if task == nil {
		s.v1Error(w, http.StatusNotFound, "NOT_FOUND", "任务不存在", "")
		return
	}

	// 如果任务完成且请求下载
	if r.URL.Query().Get("download") == "true" && task.Status == query.TaskCompleted && task.FilePath != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, task.FileName))
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, task.FilePath)
		return
	}

	s.v1Response(w, http.StatusOK, task, nil)
}

// --- 交互式 API 文档 ---

func (s *Server) handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	cfg := config.GetConfig()
	specURL := fmt.Sprintf("http://localhost:%d/api/v1/openapi.json", cfg.Port)

	html := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <title>ZTO API Proxy - API 文档</title>
    <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
    <style>
        body { margin: 0; background: #0d0f16; }
        .swagger-ui .topbar { display: none; }
        .swagger-ui { max-width: 1200px; margin: 0 auto; }
        .swagger-ui .info .title { color: #e8ecf4; }
        .swagger-ui .scheme-container { background: #121520; }
    </style>
</head>
<body>
    <div id="swagger-ui"></div>
    <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
    <script>
        SwaggerUIBundle({
            url: '` + specURL + `',
            dom_id: '#swagger-ui',
            presets: [SwaggerUIBundle.presets.apis, SwaggerUIBundle.SwaggerUIStandalonePreset],
            layout: "BaseLayout",
            deepLinking: true
        });
    </script>
</body>
</html>`

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}
