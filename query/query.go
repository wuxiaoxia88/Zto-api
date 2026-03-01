package query

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"zto-api-proxy/config"
	"zto-api-proxy/logger"
)

// QueryTemplate 查询模板
type QueryTemplate struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Category     string            `json:"category"` // "orders", "finance", "report"
	TargetURL    string            `json:"targetUrl"`
	Method       string            `json:"method"`
	Headers      map[string]string `json:"headers,omitempty"`
	BodyTemplate string            `json:"bodyTemplate"` // JSON 模板 (支持 {{.param}} 占位符)
	Parameters   []QueryParam      `json:"parameters"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

// QueryParam 查询参数定义
type QueryParam struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"` // "date", "int", "string", "enum"
	Required    bool     `json:"required"`
	Default     string   `json:"default,omitempty"`
	Description string   `json:"description"`
	Options     []string `json:"options,omitempty"` // type=enum 时的选项
}

// --- 模板持久化 ---

// TemplateStore 模板存储
type TemplateStore struct {
	Templates []QueryTemplate `json:"templates"`
	mu        sync.RWMutex
	dataPath  string
	loaded    bool
}

// NewTemplateStore 创建模板存储
func NewTemplateStore() *TemplateStore {
	cfg := config.GetConfig()
	ts := &TemplateStore{
		dataPath: filepath.Join(cfg.DataDir, "templates.json"),
	}
	return ts
}

func (ts *TemplateStore) ensureLoaded() {
	if !ts.loaded {
		ts.load()
		ts.loaded = true
	}
}

func (ts *TemplateStore) load() {
	data, err := os.ReadFile(ts.dataPath)
	if err != nil {
		ts.Templates = builtinTemplates()
		return
	}
	if err := json.Unmarshal(data, ts); err != nil {
		logger.Error("[QUERY] 解析 templates.json 失败: %v", err)
		ts.Templates = builtinTemplates()
	}
}

func (ts *TemplateStore) save() error {
	cfg := config.GetConfig()
	if err := os.MkdirAll(cfg.DataDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ts, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ts.dataPath, data, 0644)
}

// GetAll 获取所有模板
func (ts *TemplateStore) GetAll() []QueryTemplate {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	ts.ensureLoaded()
	return ts.Templates
}

// GetByID 按 ID 获取模板
func (ts *TemplateStore) GetByID(id string) *QueryTemplate {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	ts.ensureLoaded()
	for _, t := range ts.Templates {
		if t.ID == id {
			return &t
		}
	}
	return nil
}

// Add 添加模板
func (ts *TemplateStore) Add(tmpl *QueryTemplate) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.ensureLoaded()

	tmpl.ID = fmt.Sprintf("t_%d", time.Now().UnixNano())
	tmpl.CreatedAt = time.Now()
	tmpl.UpdatedAt = time.Now()
	ts.Templates = append(ts.Templates, *tmpl)
	return ts.save()
}

// Update 更新模板
func (ts *TemplateStore) Update(id string, tmpl *QueryTemplate) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.ensureLoaded()

	for i, t := range ts.Templates {
		if t.ID == id {
			tmpl.ID = id
			tmpl.CreatedAt = t.CreatedAt
			tmpl.UpdatedAt = time.Now()
			ts.Templates[i] = *tmpl
			return ts.save()
		}
	}
	return fmt.Errorf("模板不存在: %s", id)
}

// Delete 删除模板
func (ts *TemplateStore) Delete(id string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.ensureLoaded()

	for i, t := range ts.Templates {
		if t.ID == id {
			ts.Templates = append(ts.Templates[:i], ts.Templates[i+1:]...)
			return ts.save()
		}
	}
	return fmt.Errorf("模板不存在: %s", id)
}

// --- 预置模板 ---

func builtinTemplates() []QueryTemplate {
	return []QueryTemplate{
		{
			ID:          "builtin_orders",
			Name:        "预约单查询",
			Description: "按日期范围查询预约单列表 (支持站点、业务员筛选)",
			Category:    "orders",
			TargetURL:   "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteOrderTraceList",
			Method:      "POST",
			BodyTemplate: `{
				"traceQueryChannel": "ALL_PICK_CHANNEL",
				"startTime": "{{.startTime}}",
				"endTime": "{{.endTime}}",
				"pageNum": {{.pageNum}},
				"pageSize": {{.pageSize}},
				"pageIndex": {{.pageNum}}
			}`,
			Parameters: []QueryParam{
				{Name: "startTime", Type: "datetime", Required: true, Default: "today 00:00:00", Description: "开始时间"},
				{Name: "endTime", Type: "datetime", Required: true, Default: "today 23:59:59", Description: "结束时间"},
				{Name: "pageNum", Type: "int", Required: false, Default: "1", Description: "页码"},
				{Name: "pageSize", Type: "int", Required: false, Default: "50", Description: "每页数量"},
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		{
			ID:           "builtin_todo",
			Name:         "待办事项",
			Description:  "获取网点待办事项统计数据",
			Category:     "orders",
			TargetURL:    "https://preorder-query-center.gw.zt-express.com/preOrderQuery/getSiteCardFilterCount",
			Method:       "POST",
			BodyTemplate: `{"traceQueryChannel": "ALL_PICK_CHANNEL"}`,
			Parameters:   []QueryParam{},
			CreatedAt:    time.Now(),
			UpdatedAt:    time.Now(),
		},
		{
			ID:          "builtin_province_report",
			Name:        "省区报表",
			Description: "省区预约单质量报表 (按日期查询)",
			Category:    "report",
			TargetURL:   "https://orderapi.zt-express.com/opsApi/zjProvinceReport/queryZjPreOrderReport",
			Method:      "POST",
			BodyTemplate: `{
				"startTime": "{{.date}}",
				"endTime": "{{.date}}",
				"pageSize": {{.pageSize}},
				"pageIndex": {{.pageIndex}}
			}`,
			Parameters: []QueryParam{
				{Name: "date", Type: "date", Required: true, Default: "today", Description: "查询日期"},
				{Name: "pageSize", Type: "int", Required: false, Default: "100", Description: "每页数量"},
				{Name: "pageIndex", Type: "int", Required: false, Default: "1", Description: "页码"},
			},
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
	}
}

// --- CSV 导出 ---

// ExportCSV 导出数据为 CSV
func ExportCSV(data []map[string]interface{}, outputPath string) error {
	file, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer file.Close()

	// 写入 UTF-8 BOM (Excel 识别)
	file.Write([]byte{0xEF, 0xBB, 0xBF})

	writer := csv.NewWriter(file)
	defer writer.Flush()

	if len(data) == 0 {
		return nil
	}

	// 提取列名
	var headers []string
	for key := range data[0] {
		headers = append(headers, key)
	}
	writer.Write(headers)

	// 写入数据行
	for _, row := range data {
		var record []string
		for _, h := range headers {
			val := ""
			if v, ok := row[h]; ok && v != nil {
				val = fmt.Sprintf("%v", v)
			}
			record = append(record, val)
		}
		writer.Write(record)
	}

	return nil
}

// --- 后台任务队列 ---

// TaskStatus 任务状态
type TaskStatus string

const (
	TaskPending   TaskStatus = "pending"
	TaskRunning   TaskStatus = "running"
	TaskCompleted TaskStatus = "completed"
	TaskFailed    TaskStatus = "failed"
)

// ExportTask 导出任务
type ExportTask struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Status      TaskStatus `json:"status"`
	Progress    int        `json:"progress"` // 0-100
	TotalPages  int        `json:"totalPages"`
	CurrentPage int        `json:"currentPage"`
	Format      string     `json:"format"` // "csv" or "json"
	FilePath    string     `json:"filePath,omitempty"`
	FileName    string     `json:"fileName,omitempty"`
	Error       string     `json:"error,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

// TaskQueue 任务队列
type TaskQueue struct {
	tasks     map[string]*ExportTask
	mu        sync.RWMutex
	exportDir string
}

// NewTaskQueue 创建任务队列
func NewTaskQueue() *TaskQueue {
	cfg := config.GetConfig()
	exportDir := filepath.Join(cfg.DataDir, "exports")
	os.MkdirAll(exportDir, 0755)

	tq := &TaskQueue{
		tasks:     make(map[string]*ExportTask),
		exportDir: exportDir,
	}

	// 清理 24 小时前的导出文件
	go tq.cleanup()

	return tq
}

// CreateTask 创建任务
func (tq *TaskQueue) CreateTask(name, format string) *ExportTask {
	tq.mu.Lock()
	defer tq.mu.Unlock()

	id := fmt.Sprintf("task_%d", time.Now().UnixNano())
	task := &ExportTask{
		ID:        id,
		Name:      name,
		Status:    TaskPending,
		Format:    format,
		CreatedAt: time.Now(),
	}
	tq.tasks[id] = task
	return task
}

// GetTask 获取任务
func (tq *TaskQueue) GetTask(id string) *ExportTask {
	tq.mu.RLock()
	defer tq.mu.RUnlock()
	return tq.tasks[id]
}

// GetAllTasks 获取所有任务
func (tq *TaskQueue) GetAllTasks() []*ExportTask {
	tq.mu.RLock()
	defer tq.mu.RUnlock()

	result := make([]*ExportTask, 0, len(tq.tasks))
	for _, t := range tq.tasks {
		result = append(result, t)
	}
	return result
}

// UpdateTaskProgress 更新任务进度
func (tq *TaskQueue) UpdateTaskProgress(id string, currentPage, totalPages int) {
	tq.mu.Lock()
	defer tq.mu.Unlock()

	if task, ok := tq.tasks[id]; ok {
		task.CurrentPage = currentPage
		task.TotalPages = totalPages
		if totalPages > 0 {
			task.Progress = (currentPage * 100) / totalPages
		}
		task.Status = TaskRunning
	}
}

// CompleteTask 完成任务
func (tq *TaskQueue) CompleteTask(id string, filePath, fileName string) {
	tq.mu.Lock()
	defer tq.mu.Unlock()

	if task, ok := tq.tasks[id]; ok {
		task.Status = TaskCompleted
		task.Progress = 100
		task.FilePath = filePath
		task.FileName = fileName
		now := time.Now()
		task.CompletedAt = &now
	}
}

// FailTask 标记任务失败
func (tq *TaskQueue) FailTask(id string, err string) {
	tq.mu.Lock()
	defer tq.mu.Unlock()

	if task, ok := tq.tasks[id]; ok {
		task.Status = TaskFailed
		task.Error = err
	}
}

// GetExportDir 获取导出目录
func (tq *TaskQueue) GetExportDir() string {
	return tq.exportDir
}

// cleanup 清理过期文件
func (tq *TaskQueue) cleanup() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		cutoff := time.Now().Add(-24 * time.Hour)

		tq.mu.Lock()
		for id, task := range tq.tasks {
			if task.CreatedAt.Before(cutoff) {
				if task.FilePath != "" {
					os.Remove(task.FilePath)
				}
				delete(tq.tasks, id)
			}
		}
		tq.mu.Unlock()
	}
}
