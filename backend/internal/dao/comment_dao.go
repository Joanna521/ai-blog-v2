package dao

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 评论状态常量。
const (
	CommentStatusPending  = "pending"
	CommentStatusApproved = "approved"
	CommentStatusSpam     = "spam"
)

// ErrCommentNotFound 表示按 id 查询/更新/删除时没有找到对应评论。
var ErrCommentNotFound = errors.New("comment not found")

// ErrDBNotInitialized 表示 dao 层还没有被注入数据库连接。
var ErrDBNotInitialized = errors.New("comment dao: database not initialized")

// Comment 对应 comments 表中的一条评论。
type Comment struct {
	ID        int64
	ArticleID int64
	ParentID  int64
	Author    string
	Email     string
	Website   string
	Content   string
	IP        string
	UserAgent string
	Status    string
	CreatedAt time.Time
}

// queryExecutor 抽象 dao 需要的最小数据库能力，方便替换驱动或注入 mock。
type queryExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// commentDB 由 InitCommentDB 注入，未注入时所有方法返回 ErrDBNotInitialized。
var commentDB queryExecutor

// commentColumns 的字段顺序必须与 scanComment 中的 Scan 顺序保持一致。
const commentColumns = "id, article_id, parent_id, author, email, website, content, ip, user_agent, status, created_at"

const commentTableDDL = "CREATE TABLE IF NOT EXISTS comments (" +
	"id INTEGER PRIMARY KEY AUTOINCREMENT," +
	"article_id INTEGER NOT NULL," +
	"parent_id INTEGER NOT NULL DEFAULT 0," +
	"author TEXT NOT NULL," +
	"email TEXT NOT NULL DEFAULT ''," +
	"website TEXT NOT NULL DEFAULT ''," +
	"content TEXT NOT NULL," +
	"ip TEXT NOT NULL DEFAULT ''," +
	"user_agent TEXT NOT NULL DEFAULT ''," +
	"status TEXT NOT NULL DEFAULT 'approved'," +
	"created_at TEXT NOT NULL);"

const commentIndexDDL = "CREATE INDEX IF NOT EXISTS idx_comments_article_id ON comments (article_id);"

// InitCommentDB 注入评论表使用的数据库连接，通常在 main 启动时调用一次。
func InitCommentDB(db *sql.DB) {
	commentDB = db
}

// CommentDBReady 判断是否已经注入数据库连接。
func CommentDBReady() bool {
	return commentDB != nil
}

// executor 返回底层执行器，未初始化时给出明确错误。
func executor() (queryExecutor, error) {
	if commentDB == nil {
		return nil, ErrDBNotInitialized
	}
	return commentDB, nil
}

// InitCommentTable 建表并创建索引，可重复调用（幂等）。
func InitCommentTable() error {
	db, err := executor()
	if err != nil {
		return err
	}
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, commentTableDDL); err != nil {
		return fmt.Errorf("dao: create comments table: %w", err)
	}
	if _, err := db.ExecContext(ctx, commentIndexDDL); err != nil {
		return fmt.Errorf("dao: create comments index: %w", err)
	}
	return nil
}

// parseCommentTime 兼容多种时间存储格式（RFC3339 / 常见日期时间字符串）。
func parseCommentTime(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("dao: cannot parse comment time %q", v)
}

// scanComment 按 commentColumns 的顺序把一行数据扫描成 Comment。
func scanComment(scan func(dest ...any) error) (Comment, error) {
	var (
		c         Comment
		createdAt string
	)
	if err := scan(&c.ID, &c.ArticleID, &c.ParentID, &c.Author, &c.Email, &c.Website, &c.Content, &c.IP, &c.UserAgent, &c.Status, &createdAt); err != nil {
		return Comment{}, err
	}
	c.CreatedAt, _ = parseCommentTime(createdAt)
	return c, nil
}

// CreateComment 新增一条评论，成功后会回填自增主键 ID。
func CreateComment(ctx context.Context, c *Comment) error {
	db, err := executor()
	if err != nil {
		return err
	}
	if c == nil {
		return errors.New("dao: comment is nil")
	}
	if c.ArticleID <= 0 {
		return errors.New("dao: comment article_id is required")
	}
	if strings.TrimSpace(c.Author) == "" {
		return errors.New("dao: comment author is required")
	}
	if strings.TrimSpace(c.Content) == "" {
		return errors.New("dao: comment content is required")
	}
	if c.Status == "" {
		c.Status = CommentStatusApproved
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}

	query := "INSERT INTO comments (article_id, parent_id, author, email, website, content, ip, user_agent, status, created_at)" +
		" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
	res, err := db.ExecContext(ctx, query,
		c.ArticleID,
		c.ParentID,
		strings.TrimSpace(c.Author),
		c.Email,
		c.Website,
		c.Content,
		c.IP,
		c.UserAgent,
		c.Status,
		c.CreatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("dao: create comment: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil {
		c.ID = id
	}
	return nil
}

// GetCommentByID 按主键查询单条评论。
func GetCommentByID(ctx context.Context, id int64) (*Comment, error) {
	db, err := executor()
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, fmt.Errorf("dao: invalid comment id %d", id)
	}
	query := "SELECT " + commentColumns + " FROM comments WHERE id = ?"
	row := db.QueryRowContext(ctx, query, id)
	c, err := scanComment(row.Scan)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrCommentNotFound
		}
		return nil, fmt.Errorf("dao: get comment %d: %w", id, err)
	}
	return &c, nil
}

// ListCommentsByArticleID 返回某篇文章下的全部评论，按时间正序。
func ListCommentsByArticleID(ctx context.Context, articleID int64) ([]Comment, error) {
	db, err := executor()
	if err != nil {
		return nil, err
	}
	if articleID <= 0 {
		return []Comment{}, nil
	}
	query := "SELECT " + commentColumns + " FROM comments WHERE article_id = ? ORDER BY created_at ASC, id ASC"
	rows, err := db.QueryContext(ctx, query, articleID)
	if err != nil {
		return nil, fmt.Errorf("dao: list comments by article %d: %w", articleID, err)
	}
	defer rows.Close()

	list := make([]Comment, 0)
	for rows.Next() {
		c, err := scanComment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("dao: scan comment: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dao: iterate comments: %w", err)
	}
	return list, nil
}

// ListComments 分页返回某篇文章下的评论，同时返回总条数。
func ListComments(ctx context.Context, articleID int64, page, pageSize int) ([]Comment, int, error) {
	db, err := executor()
	if err != nil {
		return nil, 0, err
	}
	if articleID <= 0 {
		return []Comment{}, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	total, err := CountCommentsByArticleID(ctx, articleID)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []Comment{}, 0, nil
	}

	offset := (page - 1) * pageSize
	query := "SELECT " + commentColumns + " FROM comments WHERE article_id = ? ORDER BY created_at ASC, id ASC LIMIT ? OFFSET ?"
	rows, err := db.QueryContext(ctx, query, articleID, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("dao: list comments page: %w", err)
	}
	defer rows.Close()

	list := make([]Comment, 0, pageSize)
	for rows.Next() {
		c, err := scanComment(rows.Scan)
		if err != nil {
			return nil, 0, fmt.Errorf("dao: scan comment: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("dao: iterate comments: %w", err)
	}
	return list, total, nil
}

// CountCommentsByArticleID 统计某篇文章下的评论数量。
func CountCommentsByArticleID(ctx context.Context, articleID int64) (int, error) {
	db, err := executor()
	if err != nil {
		return 0, err
	}
	if articleID <= 0 {
		return 0, nil
	}
	var total int
	query := "SELECT COUNT(*) FROM comments WHERE article_id = ?"
	if err := db.QueryRowContext(ctx, query, articleID).Scan(&total); err != nil {
		return 0, fmt.Errorf("dao: count comments by article %d: %w", articleID, err)
	}
	return total, nil
}

// ListRecentComments 返回最近 limit 条评论（后台概览用）。
func ListRecentComments(ctx context.Context, limit int) ([]Comment, error) {
	db, err := executor()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	query := "SELECT " + commentColumns + " FROM comments ORDER BY created_at DESC, id DESC LIMIT ?"
	rows, err := db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("dao: list recent comments: %w", err)
	}
	defer rows.Close()

	list := make([]Comment, 0, limit)
	for rows.Next() {
		c, err := scanComment(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("dao: scan comment: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dao: iterate recent comments: %w", err)
	}
	return list, nil
}

// UpdateComment 更新评论的可编辑字段，影响行数为 0 时返回 ErrCommentNotFound。
func UpdateComment(ctx context.Context, c *Comment) error {
	db, err := executor()
	if err != nil {
		return err
	}
	if c == nil || c.ID <= 0 {
		return errors.New("dao: comment id is required")
	}
	if strings.TrimSpace(c.Content) == "" {
		return errors.New("dao: comment content is required")
	}
	query := "UPDATE comments SET author = ?, email = ?, website = ?, content = ?, status = ? WHERE id = ?"
	res, err := db.ExecContext(ctx, query,
		strings.TrimSpace(c.Author),
		c.Email,
		c.Website,
		c.Content,
		c.Status,
		c.ID,
	)
	if err != nil {
		return fmt.Errorf("dao: update comment %d: %w", c.ID, err)
	}
	return requireAffected(res, c.ID)
}

// UpdateCommentStatus 仅更新评论状态（审核 / 标记垃圾）。
func UpdateCommentStatus(ctx context.Context, id int64, status string) error {
	db, err := executor()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("dao: invalid comment id %d", id)
	}
	if status != CommentStatusPending && status != CommentStatusApproved && status != CommentStatusSpam {
		return fmt.Errorf("dao: invalid comment status %q", status)
	}
	query := "UPDATE comments SET status = ? WHERE id = ?"
	res, err := db.ExecContext(ctx, query, status, id)
	if err != nil {
		return fmt.Errorf("dao: update comment status %d: %w", id, err)
	}
	return requireAffected(res, id)
}

// DeleteCommentByID 删除单条评论。
func DeleteCommentByID(ctx context.Context, id int64) error {
	db, err := executor()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("dao: invalid comment id %d", id)
	}
	query := "DELETE FROM comments WHERE id = ?"
	res, err := db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("dao: delete comment %d: %w", id, err)
	}
	return requireAffected(res, id)
}

// DeleteCommentsByArticleID 删除某篇文章下的全部评论，返回删除条数。
func DeleteCommentsByArticleID(ctx context.Context, articleID int64) (int64, error) {
	db, err := executor()
	if err != nil {
		return 0, err
	}
	if articleID <= 0 {
		return 0, nil
	}
	query := "DELETE FROM comments WHERE article_id = ?"
	res, err := db.ExecContext(ctx, query, articleID)
	if err != nil {
		return 0, fmt.Errorf("dao: delete comments by article %d: %w", articleID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("dao: delete comments by article %d: %w", articleID, err)
	}
	return n, nil
}

// requireAffected 在校验到 0 行受影响时返回 ErrCommentNotFound。
func requireAffected(res sql.Result, id int64) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("dao: comment %d rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrCommentNotFound
	}
	return nil
}
