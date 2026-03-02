# ZTO API Proxy — AI Agent 对接指南

## 服务发现

AI Agent 可以通过以下端点发现和对接本服务：

```bash
curl http://localhost:8765/api/v1/discover
```

返回服务描述、版本、可用端点列表和认证方式。

---

## Claude Code Skills 集成

项目根目录包含 `skills.json` manifest 文件，兼容 Claude Code Skills 协议：

```json
{
  "name": "zto-api-proxy",
  "version": "3.0.0",
  "capabilities": ["order_query", "todo_count", "province_report", "generic_proxy", "batch_query", "data_export"],
  "endpoints": { ... }
}
```

Agent 读取 `skills.json` 即可获知：
- 可用能力 (capabilities)
- 端点路径和参数
- 认证方式
- 请求示例

---

## 标准调用流程

### 1. 发现服务

```bash
GET /api/v1/discover
```

### 2. 查看能力

```bash
GET /api/v1/capabilities
```

返回每个能力的参数 schema，Agent 可据此构造请求。

### 3. 执行查询

```bash
POST /api/v1/query
Content-Type: application/json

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

### 4. 批量查询

```bash
POST /api/v1/batch
Content-Type: application/json

{
  "queries": [
    { "targetUrl": "...", "body": { ... } },
    { "targetUrl": "...", "body": { ... } }
  ]
}
```

### 5. 检查健康

```bash
GET /api/v1/status
```

---

## 认证配置

默认 **无需认证**。如果启用了 API Key 认证：

```bash
# 创建 API Key
curl -X POST http://localhost:8765/admin/api-keys \
  -H "Content-Type: application/json" \
  -d '{"name": "my-agent", "permissions": ["read", "write"]}'

# 使用 API Key
curl http://localhost:8765/api/v1/capabilities \
  -H "X-API-Key: <返回的 key>"
```

---

## OpenAPI 规范

```bash
GET /api/v1/openapi.json
```

返回 OpenAPI 3.0 规范文件，可直接导入 Swagger UI、Postman 或任何兼容工具。

---

## 查询模板

AI Agent 可以读取预定义的查询模板，减少参数构造工作：

```bash
GET /api/v1/templates
```

返回所有模板及其参数定义，Agent 只需填充参数值即可执行查询。

---

## 错误处理

所有错误遵循 RFC 7807 格式：

```json
{
  "success": false,
  "error": {
    "code": "MISSING_URL",
    "message": "targetUrl 是必需的"
  }
}
```

Agent 应检查 `success` 字段并根据 `error.code` 决定重试策略。
