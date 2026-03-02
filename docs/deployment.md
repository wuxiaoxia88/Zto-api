# ZTO API Proxy — 部署与运维指南

## 系统要求

- **操作系统**: Windows 10/11 (64-bit)
- **内存**: 最低 256MB，建议 512MB
- **磁盘**: 100MB 程序 + 日志/导出空间
- **网络**: 需要访问中通内部 API (*.zt-express.com)
- **依赖**: 中通宝盒 (可选，用于浏览器自动化)

---

## 安装

### 编译

```bash
# 确保安装 Go 1.21+
go build -o zto-api-proxy.exe .
```

### 首次运行

```bash
./zto-api-proxy.exe
```

程序自动完成：
1. 创建 `%APPDATA%\zto-api-proxy\` 数据目录
2. 生成默认 `config.json`
3. 启动系统托盘和 HTTP 服务 (默认端口 8765)
4. 弹出浏览器进行首次登录

---

## 配置文件

路径: `%APPDATA%\zto-api-proxy\config.json`

```json
{
  "port": 8765,
  "maxRetries": 3,
  "refreshTime": "04:00",
  "preRefreshMinutes": 10,
  "authEnabled": false,
  "rateLimitPerMin": 60,
  "maxRequestBodyMB": 10
}
```

| 参数 | 默认值 | 说明 |
|------|--------|------|
| port | 8765 | HTTP 服务端口 |
| maxRetries | 3 | API 请求失败重试次数 |
| refreshTime | "04:00" | 每日自动刷新 Token 时间 |
| preRefreshMinutes | 10 | 过期前提前刷新 (分钟) |
| authEnabled | false | 启用 API Key 认证 |
| rateLimitPerMin | 60 | 每分钟请求限制 |
| maxRequestBodyMB | 10 | 请求体大小限制 (MB) |

---

## 24/7 运维

### 自启动 (Windows)

1. 将程序快捷方式放入 `%APPDATA%\Microsoft\Windows\Start Menu\Programs\Startup`
2. 或创建 Windows 服务 (NSSM)

### 健康监测

程序内置健康监测系统：

- **健康检查**: `GET /health` 返回 healthy/degraded/unhealthy
- **运行指标**: `GET /metrics` 返回 goroutines、内存、请求量
- **自动恢复**: 连续 5 次探测失败后自动触发 Token 刷新
- **断路器**: API 错误超阈值后熔断 60 秒

### 监控命令

```bash
# 健康检查
curl http://localhost:8765/health

# 运行指标
curl http://localhost:8765/metrics

# 增强状态
curl http://localhost:8765/api/v1/status
```

### 日志管理

- 日志路径: `%APPDATA%\zto-api-proxy\logs\`
- 自动轮转: 50MB 或按日期
- 日志级别: TRACE / INFO / WARN / ERROR
- 结构化日志: 包含 RequestID、时间戳

---

## 安全加固

### 启用认证

1. 修改 `config.json`，设置 `"authEnabled": true`
2. 重启服务
3. 创建 API Key:

```bash
curl -X POST http://localhost:8765/admin/api-keys \
  -H "Content-Type: application/json" \
  -d '{"name": "production", "permissions": ["read", "write", "admin"]}'
```

### 安全特性

- **API Key + HMAC-SHA256** 双重认证
- **滑动窗口限流** (60 req/min + 全局限制)
- **安全响应头** (X-Content-Type-Options, X-Frame-Options 等)
- **请求体大小限制** (默认 10MB)
- **HTTP Server 超时** (ReadHeader: 10s, Idle: 120s)

---

## 故障排除

| 问题 | 解决方案 |
|------|---------|
| 无法启动 | 检查端口 8765 是否被占用 |
| Token 无效 | 删除 token.json 后重启，重新登录 |
| 请求超时 | 检查网络连接到 *.zt-express.com |
| 内存过高 | 检查 /metrics 中的 heapAllocMB |
| 断路器打开 | 等待 60 秒自动恢复，或手动刷新 Token |

---

## 数据备份

定期备份以下文件：

```
%APPDATA%\zto-api-proxy\
├── config.json       # 配置
├── token.json        # 认证 Token
├── apikeys.json      # API Keys
├── templates.json    # 查询模板
└── logs/             # 日志 (可选)
```
