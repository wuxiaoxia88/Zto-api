package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// LogLevel 日志级别
type LogLevel int

const (
	DEBUG LogLevel = iota
	INFO
	WARN
	ERROR
)

var levelNames = map[LogLevel]string{
	DEBUG: "DEBUG",
	INFO:  "INFO",
	WARN:  "WARN",
	ERROR: "ERROR",
}

// Logger 日志记录器
type Logger struct {
	level      LogLevel
	file       *os.File
	logger     *log.Logger
	mu         sync.Mutex
	logDir     string
	currentDay string
}

var (
	defaultLogger *Logger
	once          sync.Once
)

// Init 初始化日志系统
func Init(logDir string) error {
	var err error
	once.Do(func() {
		defaultLogger, err = NewLogger(logDir, INFO)
	})
	return err
}

// NewLogger 创建新的日志记录器
func NewLogger(logDir string, level LogLevel) (*Logger, error) {
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}

	l := &Logger{
		level:  level,
		logDir: logDir,
	}

	if err := l.rotateIfNeeded(); err != nil {
		return nil, err
	}

	return l, nil
}

func (l *Logger) rotateIfNeeded() error {
	today := time.Now().Format("2006-01-02")
	needRotate := l.currentDay != today || l.file == nil

	// 检查文件大小 (50MB 轮转)
	if !needRotate && l.file != nil {
		if info, err := l.file.Stat(); err == nil && info.Size() > 50*1024*1024 {
			needRotate = true
		}
	}

	if !needRotate {
		return nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.file != nil {
		l.file.Close()
	}

	logPath := filepath.Join(l.logDir, fmt.Sprintf("service_%s.log", today))

	// 如果文件超过 50MB，添加序号
	if info, err := os.Stat(logPath); err == nil && info.Size() > 50*1024*1024 {
		for i := 1; i <= 99; i++ {
			rotated := filepath.Join(l.logDir, fmt.Sprintf("service_%s.%d.log", today, i))
			if _, err := os.Stat(rotated); os.IsNotExist(err) {
				logPath = rotated
				break
			}
		}
	}

	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}

	l.file = file
	l.currentDay = today

	// Windows GUI 模式下 stdout 可能无效，只写入文件
	var writer io.Writer = file
	if isStdoutAvailable() {
		writer = io.MultiWriter(os.Stdout, file)
	}
	l.logger = log.New(writer, "", 0)

	return nil
}

// isStdoutAvailable 检测 stdout 是否可用（Windows GUI 模式下不可用）
func isStdoutAvailable() bool {
	// 尝试获取 stdout 的文件信息
	_, err := os.Stdout.Stat()
	return err == nil
}

func (l *Logger) log(level LogLevel, format string, args ...interface{}) {
	if level < l.level {
		return
	}

	l.rotateIfNeeded()

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	prefix := fmt.Sprintf("[%s] [%s] ", timestamp, levelNames[level])
	message := fmt.Sprintf(format, args...)

	l.mu.Lock()
	l.logger.Println(prefix + message)
	// 确保日志及时写入磁盘
	if l.file != nil {
		l.file.Sync()
	}
	l.mu.Unlock()
}

// Debug 调试日志
func Debug(format string, args ...interface{}) {
	if defaultLogger != nil {
		defaultLogger.log(DEBUG, format, args...)
	}
}

// Info 信息日志
func Info(format string, args ...interface{}) {
	if defaultLogger != nil {
		defaultLogger.log(INFO, format, args...)
	}
}

// Warn 警告日志
func Warn(format string, args ...interface{}) {
	if defaultLogger != nil {
		defaultLogger.log(WARN, format, args...)
	}
}

// Error 错误日志
func Error(format string, args ...interface{}) {
	if defaultLogger != nil {
		defaultLogger.log(ERROR, format, args...)
	}
}

// Token Token 相关日志
func Token(format string, args ...interface{}) {
	Info("[TOKEN] "+format, args...)
}

// API API 相关日志
func API(format string, args ...interface{}) {
	Info("[API] "+format, args...)
}

// WithRequestID 带请求 ID 的日志
func WithRequestID(requestID string, format string, args ...interface{}) {
	Info("[REQ:%s] "+format, append([]interface{}{requestID}, args...)...)
}

// Health 健康监测相关日志
func Health(format string, args ...interface{}) {
	Info("[HEALTH] "+format, args...)
}

// Close 关闭日志器
func Close() {
	if defaultLogger != nil && defaultLogger.file != nil {
		defaultLogger.file.Close()
	}
}
