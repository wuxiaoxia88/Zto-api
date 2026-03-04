# cURL → n8n 智能转换器开发方案

## 📋 项目概述

### 背景
Toby 运营一个 ZTO API Proxy 代理服务（Go 语言开发），通过 `/proxy` 端点为 n8n 工作流提供统一的 API 调用入口。代理服务自动维护 Token，用户只需在 n8n 的 HTTP Request 节点中配置标准化的 JSON body 即可发起请求。

### 痛点
1. 每次从浏览器复制 cURL 后，需要手动转换为代理服务要求的 JSON 格式
2. 不同 API 有不同的 Content-Type（JSON vs Form-Urlencoded）
3. 日期参数需要手动替换为 n8n 动态表达式
4. 难以快速识别哪些参数是可配置的

### 目标
开发一个 Web 工具，实现：
1. **一键解析**：粘贴 cURL 自动生成标准化 JSON 配置
2. **智能识别**：自动检测 Content-Type，正确处理 JSON/Form 两种格式
3. **参数分析**：识别日期、分页、筛选等可配置参数
4. **动态表达式**：一键将日期转换为 n8n 表达式

---

## 🏗️ 技术架构

### 部署方式
- **独立 HTML 文件**：无需服务器，双击即可使用
- **可集成**：可嵌入到现有 ZTO API Proxy 控制中心

### 技术栈
- 原生 HTML/CSS/JavaScript
- 无外部依赖
- 暗黑主题 UI（与现有控制中心风格一致）

---

## 📊 支持的请求格式

### 1. JSON Body（application/json）
```bash
curl 'https://api.example.com/query' \
  -H 'Content-Type: application/json' \
  --data-raw '{"startTime":"2025-12-26","pageSize":50}'
```

**输出：**
```json
{
  "url": "https://api.example.com/query",
  "method": "POST",
  "body": {
    "startTime": "2025-12-26",
    "pageSize": 50
  }
}
```

### 2. Form URL-Encoded（application/x-www-form-urlencoded）
```bash
curl 'https://api.example.com/query' \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data-raw 'beginTime=2025-12-01&endTime=2025-12-31&pageSize=100'
```

**输出：**
```json
{
  "url": "https://api.example.com/query",
  "method": "POST",
  "headers": {
    "Content-Type": "application/x-www-form-urlencoded"
  },
  "body": "beginTime=2025-12-01&endTime=2025-12-31&pageSize=100"
}
```

### 3. URL Query String
```bash
curl 'https://api.example.com/query?startDate=20251227&endDate=20251227&pageSize=50'
```

**输出：**
```json
{
  "url": "https://api.example.com/query",
  "method": "GET",
  "body": {
    "startDate": "20251227",
    "endDate": "20251227",
    "pageSize": 50
  }
}
```

---

## 🔍 参数智能识别规则

### 日期参数（橙色标记）
识别字段名包含以下关键词的参数：
- `startTime`, `endTime`
- `startDate`, `endDate`
- `beginTime`, `beginDate`
- `createTime`, `updateTime`
- `queryDate`, `date`

同时检测值是否匹配日期格式：
- `2025-12-26 00:00:00`（datetime）
- `2025-12-26`（date）
- `20251226`（compact）

### 分页参数（蓝色标记）
- `pageSize`, `pageNum`, `pageIndex`
- `page`, `size`, `limit`, `offset`
- `pgSize`, `pgNum`, `currentPage`

### 筛选参数（紫色标记）
- `siteCode`, `searchSiteCodeList`
- `empCode`, `searchEmpCodeList`
- `status`, `type`, `channel`
- `orderType`, `traceQueryChannel`

### 其他参数（灰色）
所有非上述类别的参数

---

## 📅 n8n 日期表达式预设

### 支持的预设

| 预设 | startTime/beginTime | endTime |
|------|---------------------|---------|
| 今天 | `{{ $now.toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 昨天 | `{{ $now.minus({ days: 1 }).toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.minus({ days: 1 }).toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 最近2天 | `{{ $now.minus({ days: 1 }).toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 最近7天 | `{{ $now.minus({ days: 6 }).toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 最近30天 | `{{ $now.minus({ days: 29 }).toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 本月 | `{{ $now.startOf('month').toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.endOf('month').toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |
| 上月 | `{{ $now.minus({ months: 1 }).startOf('month').toFormat('yyyy-MM-dd') + ' 00:00:00' }}` | `{{ $now.minus({ months: 1 }).endOf('month').toFormat('yyyy-MM-dd') + ' 23:59:59' }}` |

### 日期格式自适应

根据原始值的格式，自动选择对应的表达式：

| 原始格式 | 示例 | 表达式格式 |
|----------|------|-----------|
| datetime | `2025-12-26 00:00:00` | `'yyyy-MM-dd' + ' 00:00:00'` |
| date | `2025-12-26` | `'yyyy-MM-dd'` |
| compact | `20251226` | `'yyyyMMdd'` |

---

## 🛠️ 核心功能实现

### 1. cURL 解析器

```javascript
function parseCurl(curlString) {
  // 1. 规范化（处理多行）
  const normalized = curlString
    .replace(/\\\s*\n/g, ' ')
    .replace(/\s+/g, ' ');

  // 2. 提取 URL
  const urlMatch = normalized.match(/curl\s+['"]?([^'">\s]+)['"]?/i);
  
  // 3. 提取 Method
  const methodMatch = normalized.match(/-X\s+['"]?(\w+)['"]?/i);
  
  // 4. 提取 Headers
  const headers = extractHeaders(normalized);
  
  // 5. 提取 Body
  const body = extractBody(normalized);
  
  // 6. 检测 Content-Type
  const contentType = detectContentType(headers, body);
  
  return { url, method, headers, body, contentType };
}
```

### 2. Content-Type 检测

```javascript
function detectContentType(headers, bodyString) {
  // 优先从 headers 检测
  const contentTypeHeader = headers['content-type'] || '';
  
  if (contentTypeHeader.includes('x-www-form-urlencoded')) {
    return 'form';
  }
  if (contentTypeHeader.includes('application/json')) {
    return 'json';
  }
  
  // 从 body 格式推断
  if (bodyString.startsWith('{')) {
    return 'json';
  }
  if (bodyString.includes('=') && !bodyString.startsWith('{')) {
    return 'form';
  }
  
  return 'json'; // 默认
}
```

### 3. 输出生成

```javascript
function generateOutput(parsed) {
  const output = {
    url: parsed.url,
    method: parsed.method
  };

  if (parsed.contentType === 'form') {
    // Form 格式：body 为字符串，需要 Content-Type header
    output.headers = {
      'Content-Type': 'application/x-www-form-urlencoded'
    };
    output.body = objectToUrlEncoded(parsed.body);
  } else {
    // JSON 格式：body 为对象
    output.body = parsed.body;
  }

  return output;
}

function objectToUrlEncoded(obj) {
  return Object.entries(obj)
    .map(([key, value]) => {
      // n8n 表达式不编码
      if (String(value).includes('{{')) {
        return `${key}=${value}`;
      }
      return `${key}=${encodeURIComponent(value)}`;
    })
    .join('&');
}
```

### 4. 参数分析

```javascript
const DATE_FIELDS = ['startTime', 'endTime', 'startDate', 'endDate', 'beginTime', 'beginDate'];
const PAGE_FIELDS = ['pageSize', 'pageNum', 'pageIndex', 'currentPage', 'page', 'size'];
const FILTER_FIELDS = ['siteCode', 'status', 'type', 'channel', 'orderType'];

function analyzeParams(body) {
  const result = { date: [], page: [], filter: [], fixed: [] };
  
  for (const [key, value] of Object.entries(body)) {
    const lowerKey = key.toLowerCase();
    
    if (DATE_FIELDS.some(f => lowerKey.includes(f.toLowerCase()))) {
      result.date.push({ key, value });
    } else if (PAGE_FIELDS.some(f => lowerKey.includes(f.toLowerCase()))) {
      result.page.push({ key, value });
    } else if (FILTER_FIELDS.some(f => lowerKey.includes(f.toLowerCase()))) {
      result.filter.push({ key, value });
    } else {
      result.fixed.push({ key, value });
    }
  }
  
  return result;
}
```

### 5. 日期预设应用

```javascript
function applyDatePreset(presetName, body, contentType) {
  const presets = {
    today: {
      datetime: {
        start: "{{ $now.toFormat('yyyy-MM-dd') + ' 00:00:00' }}",
        end: "{{ $now.toFormat('yyyy-MM-dd') + ' 23:59:59' }}"
      },
      date: {
        start: "{{ $now.toFormat('yyyy-MM-dd') }}",
        end: "{{ $now.toFormat('yyyy-MM-dd') }}"
      },
      compact: {
        start: "{{ $now.toFormat('yyyyMMdd') }}",
        end: "{{ $now.toFormat('yyyyMMdd') }}"
      }
    },
    // ... 其他预设
  };

  const preset = presets[presetName];
  
  // 遍历日期字段，根据原始格式应用对应表达式
  for (const [key, value] of Object.entries(body)) {
    if (isDateField(key)) {
      const format = detectDateFormat(value);
      const isStart = key.toLowerCase().includes('start') || 
                      key.toLowerCase().includes('begin');
      body[key] = isStart ? preset[format].start : preset[format].end;
    }
  }

  // 如果是 form 格式，重新序列化为字符串
  if (contentType === 'form') {
    return objectToUrlEncoded(body);
  }
  return body;
}
```

---

## 🎨 UI 设计规范

### 配色方案（暗黑主题）

```css
:root {
  --bg-primary: #0d1117;      /* 主背景 */
  --bg-secondary: #161b22;    /* 卡片背景 */
  --bg-tertiary: #21262d;     /* 次级背景 */
  --border-color: #30363d;    /* 边框 */
  --text-primary: #e6edf3;    /* 主文字 */
  --text-secondary: #8b949e;  /* 次级文字 */
  --accent-blue: #58a6ff;     /* 强调蓝 */
  --accent-green: #3fb950;    /* 成功绿 */
  --accent-orange: #d29922;   /* 警告橙/日期 */
  --accent-purple: #a371f7;   /* 紫色/筛选 */
  --accent-cyan: #39c5cf;     /* 青色/代码 */
}
```

### 字体

```css
/* 代码区域 */
font-family: 'JetBrains Mono', 'Fira Code', monospace;

/* 界面文字 */
font-family: 'Noto Sans SC', -apple-system, sans-serif;
```

### 布局结构

```
┌─────────────────────────────────────────────────────────────┐
│  Header: Logo + 标题 + 代理地址配置                          │
├─────────────────────────────┬───────────────────────────────┤
│  输入面板                    │  输出面板                      │
│  - cURL 文本框              │  - JSON 预览（语法高亮）        │
│  - 智能解析按钮              │  - 复制按钮                    │
│  - 清空/示例按钮             │                               │
├─────────────────────────────┴───────────────────────────────┤
│  参数分析面板                                                │
│  - 📅 日期参数（橙色标签）                                   │
│  - 📄 分页参数（蓝色标签）                                   │
│  - 🔍 筛选参数（紫色标签）                                   │
│  - ⚙️ 其他参数（灰色标签）                                   │
│  - 日期预设按钮组                                            │
├─────────────────────────────────────────────────────────────┤
│  使用提示区域                                                │
└─────────────────────────────────────────────────────────────┘
```

---

## 📁 文件结构

### 方案 A：独立 HTML 文件
```
curl-to-n8n-converter.html  # 单文件，包含所有 HTML/CSS/JS
```

### 方案 B：集成到控制中心
```
server/
├── static/
│   ├── index.html          # 原控制中心首页
│   ├── converter.html      # 新增：转换器页面
│   └── shared/
│       ├── styles.css      # 共享样式
│       └── utils.js        # 共享工具函数
```

---

## 🧪 测试用例

### 测试 1：JSON Body 请求
**输入：**
```bash
curl 'https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteOrderTraceList' \
  -H 'content-type: application/json' \
  --data-raw '{"traceQueryChannel":"ALL_PICK_CHANNEL","startTime":"2025-12-26 00:00:00","endTime":"2025-12-27 23:59:59","pageNum":1,"pageSize":50}'
```

**期望输出：**
```json
{
  "url": "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteOrderTraceList",
  "method": "POST",
  "body": {
    "traceQueryChannel": "ALL_PICK_CHANNEL",
    "startTime": "2025-12-26 00:00:00",
    "endTime": "2025-12-27 23:59:59",
    "pageNum": 1,
    "pageSize": 50
  }
}
```

### 测试 2：Form URL-Encoded 请求
**输入：**
```bash
curl 'https://efbag-api.zt-express.com/zto/fee/integration/site/query/count' \
  -H 'Content-Type: application/x-www-form-urlencoded' \
  --data-raw 'siteType=0&beginTime=2025-12-01&endTime=2025-12-31&pageSize=100&currentPage=1'
```

**期望输出：**
```json
{
  "url": "https://efbag-api.zt-express.com/zto/fee/integration/site/query/count",
  "method": "POST",
  "headers": {
    "Content-Type": "application/x-www-form-urlencoded"
  },
  "body": "siteType=0&beginTime=2025-12-01&endTime=2025-12-31&pageSize=100&currentPage=1"
}
```

### 测试 3：应用日期预设（本月）
**应用预设后 Form 格式期望输出：**
```json
{
  "url": "https://efbag-api.zt-express.com/zto/fee/integration/site/query/count",
  "method": "POST",
  "headers": {
    "Content-Type": "application/x-www-form-urlencoded"
  },
  "body": "siteType=0&beginTime={{ $now.startOf('month').toFormat('yyyy-MM-dd') }}&endTime={{ $now.endOf('month').toFormat('yyyy-MM-dd') }}&pageSize=100&currentPage=1"
}
```

### 测试 4：URL Query String
**输入：**
```bash
curl 'https://xmf-api.zt-express.com/dispsign/beeSiteDispSign?startDate=20251227&endDate=20251227&siteCollect=1&pgNum=1&pgSize=50'
```

**期望输出：**
```json
{
  "url": "https://xmf-api.zt-express.com/dispsign/beeSiteDispSign",
  "method": "GET",
  "body": {
    "startDate": "20251227",
    "endDate": "20251227",
    "siteCollect": 1,
    "pgNum": 1,
    "pgSize": 50
  }
}
```

---

## 🚀 后续扩展（可选）

### 1. 批量转换
支持一次粘贴多个 cURL，批量生成配置

### 2. 历史记录
使用 localStorage 保存最近转换的配置

### 3. 模板管理
保存常用请求为模板，快速复用

### 4. n8n 工作流生成
直接生成完整的 n8n 工作流 JSON，可导入 n8n

### 5. 与代理服务集成
- 在控制中心添加转换器页面
- 支持直接测试转换后的配置
- 查看历史请求记录

---

## 📝 开发清单

- [ ] 基础 HTML 结构
- [ ] 暗黑主题 CSS 样式
- [ ] cURL 解析核心逻辑
- [ ] Content-Type 自动检测
- [ ] JSON/Form 两种输出格式
- [ ] 参数智能分析
- [ ] 日期预设功能
- [ ] 语法高亮显示
- [ ] 复制到剪贴板
- [ ] 粘贴自动解析
- [ ] 响应式布局
- [ ] 测试用例验证

---

## 📎 附录：现有代理服务接口

### /proxy 端点

**JSON Body 请求：**
```json
{
  "url": "https://api.example.com/query",
  "method": "POST",
  "body": {
    "key": "value"
  }
}
```

**Form URL-Encoded 请求：**
```json
{
  "url": "https://api.example.com/query",
  "method": "POST",
  "headers": {
    "Content-Type": "application/x-www-form-urlencoded"
  },
  "body": "key=value&key2=value2"
}
```

**带自定义 Headers：**
```json
{
  "url": "https://api.example.com/query",
  "method": "POST",
  "headers": {
    "siteinfo": "eyJzaXRlQ29kZSI6...",
    "x-zop-ns": "shenzhou-"
  },
  "body": { ... }
}
```
