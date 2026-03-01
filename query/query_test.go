package query

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewTemplateStore(t *testing.T) {
	tmpDir := filepath.Join(os.TempDir(), "zto-query-test")
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)

	ts := &TemplateStore{
		dataPath: filepath.Join(tmpDir, "templates.json"),
	}

	templates := ts.GetAll()
	// 应有 3 个内置模板
	if len(templates) < 3 {
		t.Errorf("应有至少 3 个内置模板, 实际 %d", len(templates))
	}
}

func TestTemplateStore_CRUD(t *testing.T) {
	tmpDir := filepath.Join(os.TempDir(), "zto-query-test-crud")
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)

	ts := &TemplateStore{
		dataPath: filepath.Join(tmpDir, "templates.json"),
	}

	// 添加
	tmpl := &QueryTemplate{
		Name:        "测试模板",
		Description: "单元测试用",
		Category:    "test",
		TargetURL:   "http://test.com/api",
		Method:      "POST",
	}
	err := ts.Add(tmpl)
	if err != nil {
		t.Fatalf("添加模板失败: %v", err)
	}

	all := ts.GetAll()
	found := false
	var addedID string
	for _, tt := range all {
		if tt.Name == "测试模板" {
			found = true
			addedID = tt.ID
			break
		}
	}
	if !found {
		t.Fatal("添加后应能找到模板")
	}

	// 查找
	got := ts.GetByID(addedID)
	if got == nil {
		t.Fatal("GetByID 应返回模板")
	}
	if got.Description != "单元测试用" {
		t.Errorf("描述不匹配: %s", got.Description)
	}

	// 更新
	tmpl.Description = "更新后的描述"
	err = ts.Update(addedID, tmpl)
	if err != nil {
		t.Fatalf("更新模板失败: %v", err)
	}
	got = ts.GetByID(addedID)
	if got.Description != "更新后的描述" {
		t.Errorf("更新后描述不匹配: %s", got.Description)
	}

	// 删除
	err = ts.Delete(addedID)
	if err != nil {
		t.Fatalf("删除模板失败: %v", err)
	}
	got = ts.GetByID(addedID)
	if got != nil {
		t.Error("删除后不应能找到模板")
	}

	// 删除不存在的
	err = ts.Delete("nonexistent")
	if err == nil {
		t.Error("删除不存在的模板应返回错误")
	}
}

func TestExportCSV(t *testing.T) {
	tmpDir := filepath.Join(os.TempDir(), "zto-csv-test")
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)

	data := []map[string]interface{}{
		{"name": "张三", "age": 25, "city": "杭州"},
		{"name": "李四", "age": 30, "city": "上海"},
	}

	outputPath := filepath.Join(tmpDir, "test.csv")
	err := ExportCSV(data, outputPath)
	if err != nil {
		t.Fatalf("导出 CSV 失败: %v", err)
	}

	// 验证文件存在
	if _, err := os.Stat(outputPath); os.IsNotExist(err) {
		t.Fatal("CSV 文件应存在")
	}

	// 验证内容
	content, _ := os.ReadFile(outputPath)
	if len(content) < 10 {
		t.Error("CSV 文件内容过短")
	}

	// 验证 BOM
	if content[0] != 0xEF || content[1] != 0xBB || content[2] != 0xBF {
		t.Error("CSV 文件应包含 UTF-8 BOM (Excel 需要)")
	}
}

func TestExportCSV_Empty(t *testing.T) {
	tmpDir := filepath.Join(os.TempDir(), "zto-csv-empty-test")
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)

	outputPath := filepath.Join(tmpDir, "empty.csv")
	err := ExportCSV([]map[string]interface{}{}, outputPath)
	if err != nil {
		t.Fatalf("导出空 CSV 失败: %v", err)
	}
}

func TestTaskQueue(t *testing.T) {
	tmpDir := filepath.Join(os.TempDir(), "zto-task-test")
	os.MkdirAll(tmpDir, 0755)
	defer os.RemoveAll(tmpDir)

	tq := &TaskQueue{
		tasks:     make(map[string]*ExportTask),
		exportDir: tmpDir,
	}

	// 创建任务
	task := tq.CreateTask("测试导出", "csv")
	if task.ID == "" {
		t.Fatal("任务 ID 不应为空")
	}
	if task.Status != TaskPending {
		t.Errorf("新任务应为 pending, 实际: %s", task.Status)
	}

	// 更新进度
	tq.UpdateTaskProgress(task.ID, 3, 10)
	got := tq.GetTask(task.ID)
	if got.Progress != 30 {
		t.Errorf("进度应为 30%%, 实际: %d%%", got.Progress)
	}
	if got.Status != TaskRunning {
		t.Errorf("进行中任务应为 running, 实际: %s", got.Status)
	}

	// 完成任务
	tq.CompleteTask(task.ID, "/tmp/test.csv", "test.csv")
	got = tq.GetTask(task.ID)
	if got.Status != TaskCompleted {
		t.Errorf("完成后应为 completed, 实际: %s", got.Status)
	}
	if got.Progress != 100 {
		t.Errorf("完成后进度应为 100, 实际: %d", got.Progress)
	}

	// 获取所有任务
	all := tq.GetAllTasks()
	if len(all) != 1 {
		t.Errorf("应有 1 个任务, 实际 %d", len(all))
	}

	// 失败任务
	task2 := tq.CreateTask("失败测试", "json")
	tq.FailTask(task2.ID, "超时")
	got2 := tq.GetTask(task2.ID)
	if got2.Status != TaskFailed {
		t.Errorf("应为 failed, 实际: %s", got2.Status)
	}
	if got2.Error != "超时" {
		t.Errorf("错误信息不匹配: %s", got2.Error)
	}
}
