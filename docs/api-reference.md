# ZTO API Proxy — API 参考文档

> 版本: 3.0.0 | 基础路径: `http://localhost:8765`

## 认证

所有需要认证的端点支持 API Key 认证:

```
X-API-Key: your-api-key-here
```

认证默认关闭 (`authEnabled: false`)。启用后通过 `POST /admin/api-keys` 创建 Key。

---

## v1 标准化 API

### 服务发现

```
GET /api/v1/discover
```

**无需认证。** 返回服务描述、版本、可用端点列表。

### 能力声明

```
GET /api/v1/capabilities
```

返回可用的查询类型和参数 schema。

### 通用查询

```
POST /api/v1/query
```

| 参数 | 类型 | 必填 | 说明 |
|------|------|------|------|
| targetUrl | string | ✅ | 目标 API URL |
| method | string | ❌ | HTTP 方法 (默认 POST) |
| headers | object | ❌ | 自定义请求头 |
| body | object | ❌ | 请求体 |
| timeout | int | ❌ | 超时 (秒) |

**请求示例：**

```json
{
  "targetUrl": "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteOrderTraceList",
  "method": "POST",
  "body": {
    "traceQueryChannel": "ALL_PICK_CHANNEL",
    "startTime": "2025-01-01 00:00:00",
    "endTime": "2025-01-01 23:59:59",
    "pageNum": 1,
    "pageSize": 50
  }
}
```

### 批量查询

```
POST /api/v1/batch
```

一次执行多个查询 (最多 20 条):

```json
{
  "queries": [
    { "targetUrl": "...", "body": { ... } },
    { "targetUrl": "...", "body": { ... } }
  ]
}
```

### 服务状态

```
GET /api/v1/status
```

返回服务健康、Token 有效性、运行指标。

### 查询模板

```
GET    /api/v1/templates         — 获取所有模板
POST   /api/v1/templates         — 创建模板 (body: QueryTemplate)
GET    /api/v1/templates/{id}    — 获取指定模板
PUT    /api/v1/templates/{id}    — 更新模板
DELETE /api/v1/templates/{id}    — 删除模板
```

### 导出任务

```
GET /api/v1/tasks              — 获取所有任务
GET /api/v1/tasks/{id}         — 获取任务状态
GET /api/v1/tasks/{id}?download=true — 下载完成的文件
```

### OpenAPI

```
GET /api/v1/openapi.json       — OpenAPI 3.0 规范文件
```

### 交互式文档

```
GET /api/v1/docs               — 内嵌 Swagger UI 文档
```

---

## 管理端点

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/status` | 服务状态 |
| POST | `/refresh` | 刷新 Token |
| GET | `/health` | 健康检查 |
| GET | `/metrics` | 运行指标 |
| POST | `/admin/api-keys` | 创建 API Key |
| GET | `/admin/api-keys` | 列出 API Key |
| DELETE | `/admin/api-keys/{id}` | 删除 API Key |
| POST | `/admin/save-config` | 保存配置 |

---

## 标准响应格式

```json
{
  "success": true,
  "data": { ... },
  "meta": {
    "requestId": "1234567890",
    "durationMs": 42,
    "timestamp": "2025-01-01T00:00:00Z",
    "version": "3.0.0"
  }
}
```

**错误响应 (RFC 7807)：**

```json
{
  "success": false,
  "error": {
    "code": "MISSING_URL",
    "message": "targetUrl 是必需的",
    "details": ""
  }
}
```

## 错误码

| 代码 | HTTP 状态 | 说明 |
|------|-----------|------|
| INVALID_REQUEST | 400 | 请求体解析失败 |
| MISSING_URL | 400 | 缺少 targetUrl |
| EMPTY_BATCH | 400 | 批量查询列表为空 |
| BATCH_TOO_LARGE | 400 | 超过 20 条限制 |
| METHOD_NOT_ALLOWED | 405 | HTTP 方法不支持 |
| AUTH_REQUIRED | 401 | 需要认证 |
| RATE_LIMITED | 429 | 触发限流 |
| PROXY_ERROR | 500+ | 代理请求失败 |
