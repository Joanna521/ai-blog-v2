package dao

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlog "gorm.io/gorm/logger"
)

const (
	// DefaultDBFile 默认 SQLite 数据文件路径（相对进程工作目录）。
	DefaultDBFile = "data/blog.db"

	dbFileEnvKey    = "DB_FILE"
	dbDebugEnvKey   = "DB_DEBUG"
	dbBusyTimeoutMs = "5000"
	dbJournalMode   = "wal"

	// SQLite 单写者模型：连接池保持较小规模，避免 database is locked。
	maxOpenConns    = 1
	maxIdleConns    = 1
	connMaxLifetime = time.Hour

	pingTimeout   = 5 * time.Second
	slowThreshold = 200 * time.Millisecond

	serviceName = "ai-blog-v2"
)

var (
	initOnce   sync.Once
	instance   *gorm.DB
	initErr    error
	currentDSN string
)

// Init 初始化全局数据库连接（幂等，多次调用只会真正执行一次）。
// models 为可选参数，传入后会执行一次 AutoMigrate。
func Init(models ...any) error {
	initOnce.Do(func() {
		instance, initErr = open(models...)
		if initErr != nil {
			log.Printf("[%s][dao] init database failed: %v", serviceName, initErr)
			return
		}
		log.Printf("[%s][dao] database ready: %s", serviceName, DSN())
	})
	return initErr
}

// DB 返回全局 *gorm.DB；若尚未初始化，会用默认配置懒加载一次。
func DB() *gorm.DB {
	if instance == nil {
		if err := Init(); err != nil {
			log.Printf("[%s][dao] lazy init database failed: %v", serviceName, err)
		}
	}
	return instance
}

// MustDB 返回全局 *gorm.DB，不可用时直接 panic（用于启动阶段强校验）。
func MustDB() *gorm.DB {
	db := DB()
	if db == nil {
		panic("dao: database is not available")
	}
	return db
}

// AutoMigrate 对给定模型做增量表结构迁移。
func AutoMigrate(models ...any) error {
	db := DB()
	if db == nil {
		return errors.New("dao: database is not initialized")
	}
	if len(models) == 0 {
		return nil
	}
	if err := db.AutoMigrate(models...); err != nil {
		return fmt.Errorf("dao: auto migrate: %w", err)
	}
	return nil
}

// WithTx 在一个事务中执行 fn，fn 返回 error 时自动回滚。
func WithTx(fn func(tx *gorm.DB) error) error {
	db := DB()
	if db == nil {
		return errors.New("dao: database is not initialized")
	}
	if fn == nil {
		return nil
	}
	return db.Transaction(fn)
}

// Ping 检查底层连接可用性。
func Ping(ctx context.Context) error {
	db := DB()
	if db == nil {
		return errors.New("dao: database is not initialized")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("dao: access underlying sql.DB: %w", err)
	}
	if ctx == nil {
		ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
		defer cancel()
	}
	return sqlDB.PingContext(ctx)
}

// DBStats 返回底层连接池统计信息，便于健康检查接口使用。
func DBStats() (sql.DBStats, error) {
	db := DB()
	if db == nil {
		return sql.DBStats{}, errors.New("dao: database is not initialized")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return sql.DBStats{}, fmt.Errorf("dao: access underlying sql.DB: %w", err)
	}
	return sqlDB.Stats(), nil
}

// DSN 返回当前使用的数据源标识（文件绝对路径 + pragma 参数）。
func DSN() string {
	return currentDSN
}

// Close 关闭底层连接池。
func Close() error {
	if instance == nil {
		return nil
	}
	sqlDB, err := instance.DB()
	if err != nil {
		return fmt.Errorf("dao: access underlying sql.DB: %w", err)
	}
	if err := sqlDB.Close(); err != nil {
		return fmt.Errorf("dao: close database: %w", err)
	}
	log.Printf("[%s][dao] database closed", serviceName)
	return nil
}

// Reset 仅用于测试：关闭当前连接并重置单例状态。
func Reset() error {
	err := Close()
	initOnce = sync.Once{}
	instance = nil
	initErr = nil
	currentDSN = ""
	return err
}

func open(models ...any) (*gorm.DB, error) {
	dsn, err := buildDSN()
	if err != nil {
		return nil, err
	}

	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                                   newLogger(),
		DisableForeignKeyConstraintWhenMigrating: true,
		AllowGlobalUpdate:                        false,
		NowFunc:                                  func() time.Time { return time.Now().Local() },
	})
	if err != nil {
		return nil, fmt.Errorf("dao: open sqlite: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("dao: access underlying sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxIdleConns)
	sqlDB.SetConnMaxLifetime(connMaxLifetime)

	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("dao: ping sqlite: %w", err)
	}

	applyPragmas(db)
	currentDSN = dsn

	if len(models) > 0 {
		if err := db.AutoMigrate(models...); err != nil {
			return nil, fmt.Errorf("dao: auto migrate: %w", err)
		}
	}

	return db, nil
}

func buildDSN() (string, error) {
	file := strings.TrimSpace(os.Getenv(dbFileEnvKey))
	if file == "" {
		file = DefaultDBFile
	}

	absPath, err := filepath.Abs(file)
	if err != nil {
		return "", fmt.Errorf("dao: resolve db file path: %w", err)
	}

	if err := ensureDir(filepath.Dir(absPath)); err != nil {
		return "", err
	}

	pragmas := []string{
		"_pragma=busy_timeout(" + dbBusyTimeoutMs + ")",
		"_pragma=journal_mode(" + dbJournalMode + ")",
		"_pragma=foreign_keys(1)",
		"_pragma=synchronous(NORMAL)",
	}

	return absPath + "?" + strings.Join(pragmas, "&"), nil
}

func ensureDir(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("dao: create db directory %s: %w", dir, err)
	}
	return nil
}

func applyPragmas(db *gorm.DB) {
	statements := []string{
		"PRAGMA busy_timeout = " + dbBusyTimeoutMs,
		"PRAGMA journal_mode = " + dbJournalMode,
		"PRAGMA foreign_keys = ON",
		"PRAGMA synchronous = NORMAL",
	}
	for _, stmt := range statements {
		if err := db.Exec(stmt).Error; err != nil {
			log.Printf("[%s][dao] exec %q failed: %v", serviceName, stmt, err)
		}
	}
}

func newLogger() gormlog.Interface {
	level := gormlog.Warn
	if isDebug() {
		level = gormlog.Info
	}
	return gormlog.New(gormlog.Config{
		SlowThreshold:             slowThreshold,
		LogLevel:                  level,
		Logger:                    log.New(os.Stdout, "[gorm] ", log.LstdFlags),
		IgnoreRecordNotFoundError: true,
		ParameterizedErrors:       []error{gorm.ErrRecordNotFound},
	})
}

func isDebug() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(dbDebugEnvKey))) {
	case "1", "true", "yes", "on", "debug":
		return true
	default:
		return false
	}
}
