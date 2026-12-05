// Package dao 提供 ai-blog-v2 的数据访问层实现。
//
// 本文件实现文章(Post)相关的持久化操作，基于标准库 database/sql，
// 不绑定具体驱动：驱动注册与连接初始化由 cmd/main.go 或独立的 db 包完成，
// 之后通过 InitPostDAO(db) 注入本 DAO。
package dao

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// PostStatusDraft 草稿状态。
	PostStatusDraft = "draft"
	// PostStatusPublished 已发布状态。
	PostStatusPublished = "published"
	// PostStatusArchived 已归档状态。
	PostStatusArchived = "archived"

	// PostTable 文章表名。
	PostTable = "posts"
	// TagSeparator 标签在数据库中的分隔符（tags 字段以逗号分隔存储）。
	TagSeparator = ","

	// DefaultPageSize 默认分页大小。
	DefaultPageSize = 10
	// MaxPageSize 允许的最大分页大小。
	MaxPageSize = 100
)

// postSelectColumns 统一的查询列顺序，必须与 scanPost 的扫描顺序保持一致。
const postSelectColumns = "id, title, slug, summary, content, cover_image, tags, status, view_count, published_at, created_at, updated_at"

// ---------------------------------------------------------------------------
// 错误
// ---------------------------------------------------------------------------

var (
	// ErrDAOUnavailable 表示 DAO 尚未注入数据库连接。
	ErrDAOUnavailable = errors.New("dao: database is not initialized")
	// ErrPostNotFound 表示目标文章不存在。
	ErrPostNotFound = errors.New("dao: post not found")
	// ErrPostSlugExists 表示 slug 唯一约束冲突。
	ErrPostSlugExists = errors.New("dao: post slug already exists")
	// ErrInvalidPostStatus 表示文章状态非法。
	ErrInvalidPostStatus = errors.New("dao: invalid post status")
	// ErrInvalidPostInput 表示文章入参校验失败。
	ErrInvalidPostInput = errors.New("dao: invalid post input")
)

// ---------------------------------------------------------------------------
// 模型
// ---------------------------------------------------------------------------

// Post 文章实体。Content 存放 Markdown 原文，Tags 在数据库中以逗号分隔字符串存储。
type Post struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Summary     string     `json:"summary"`
	Content     string     `json:"content"`
	CoverImage  string     `json:"cover_image"`
	Tags        []string   `json:"tags"`
	Status      string     `json:"status"`
	ViewCount   int64      `json:"view_count"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Validate 校验文章必填字段与状态合法性。
func (p *Post) Validate() error {
	if p == nil {
		return fmt.Errorf("%w: post is nil", ErrInvalidPostInput)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalidPostInput)
	}
	if strings.TrimSpace(p.Slug) == "" {
		return fmt.Errorf("%w: slug is required", ErrInvalidPostInput)
	}
	if !IsValidPostStatus(p.Status) {
		return fmt.Errorf("%w: %s", ErrInvalidPostStatus, p.Status)
	}
	return nil
}

// PostPatch 文章部分更新载荷，仅更新非 nil 字段。
type PostPatch struct {
	Title       *string
	Slug        *string
	Summary     *string
	Content     *string
	CoverImage  *string
	Tags        *[]string
	Status      *string
	PublishedAt *time.Time
}

// IsEmpty 判断是否没有任何待更新字段。
func (p PostPatch) IsEmpty() bool {
	return p.Title == nil && p.Slug == nil && p.Summary == nil && p.Content == nil &&
		p.CoverImage == nil && p.Tags == nil && p.Status == nil && p.PublishedAt == nil
}

// PostQuery 文章列表查询条件。
type PostQuery struct {
	Keyword  string // 模糊匹配 title / summary / content
	Status   string // 精确匹配状态，空表示不限
	Tag      string // 精确匹配单个标签
	Page     int
	PageSize int
	OrderBy  string // created_at | updated_at | published_at | view_count | id
	Desc     bool
}

// PostList 文章分页结果。
type PostList struct {
	Total    int64  `json:"total"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Items    []Post `json:"items"`
}

// TagCount 标签聚合统计项。
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// ---------------------------------------------------------------------------
// 工具函数
// ---------------------------------------------------------------------------

// IsValidPostStatus 判断状态是否为受支持取值。
func IsValidPostStatus(status string) bool {
	switch status {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
		return true
	default:
		return false
	}
}

// SplitTags 将存储用标签字符串切分为去重后的切片。
func SplitTags(raw string) []string {
	parts := strings.Split(raw, TagSeparator)
	tags := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		tag := strings.TrimSpace(part)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		tags = append(tags, tag)
	}
	return tags
}

// JoinTags 将标签切片序列化为存储字符串（去空、去重）。
func JoinTags(tags []string) string {
	if len(tags) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(tags))
	parts := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		parts = append(parts, tag)
	}
	return strings.Join(parts, TagSeparator)
}

// normalize 归一化分页与排序参数。
func (q PostQuery) normalize() (PostQuery, error) {
	out := q
	out.Keyword = strings.TrimSpace(q.Keyword)
	out.Tag = strings.TrimSpace(q.Tag)
	if out.Status != "" && !IsValidPostStatus(out.Status) {
		return out, fmt.Errorf("%w: %s", ErrInvalidPostStatus, out.Status)
	}
	if out.Page < 1 {
		out.Page = 1
	}
	if out.PageSize < 1 {
		out.PageSize = DefaultPageSize
	}
	if out.PageSize > MaxPageSize {
		out.PageSize = MaxPageSize
	}
	switch strings.ToLower(strings.TrimSpace(out.OrderBy)) {
	case "updated_at", "published_at", "view_count", "id":
		out.OrderBy = strings.ToLower(strings.TrimSpace(out.OrderBy))
	case "", "created_at":
		out.OrderBy = "created_at"
	default:
		return out, fmt.Errorf("%w: unsupported order_by %s", ErrInvalidPostInput, out.OrderBy)
	}
	return out, nil
}

// offset 返回当前页的偏移量。
func (q PostQuery) offset() int {
	return (q.Page - 1) * q.PageSize
}

// flexTime 兼容不同 SQLite 驱动返回的时间类型（time.Time / []byte / string）。
type flexTime struct {
	t     time.Time
	valid bool
}

// Scan 实现 sql.Scanner。
func (f *flexTime) Scan(src interface{}) error {
	switch value := src.(type) {
	case nil:
		f.t = time.Time{}
		f.valid = false
		return nil
	case time.Time:
		f.t = value
		f.valid = true
		return nil
	case []byte:
		return f.parse(string(value))
	case string:
		return f.parse(value)
	default:
		return fmt.Errorf("dao: unsupported time source type %T", src)
	}
}

func (f *flexTime) parse(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		f.t = time.Time{}
		f.valid = false
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, raw); err == nil {
			f.t = parsed
			f.valid = true
			return nil
		}
	}
	return fmt.Errorf("dao: cannot parse time value %q", raw)
}

// Value 实现 driver.Valuer。
func (f flexTime) Value() (interface{}, error) {
	if !f.valid {
		return nil, nil
	}
	return f.t, nil
}

// Time 返回解析后的时间。
func (f flexTime) Time() time.Time { return f.t }

// Valid 返回是否解析成功。
func (f flexTime) Valid() bool { return f.valid }

// ---------------------------------------------------------------------------
// DAO
// ---------------------------------------------------------------------------

// PostDAO 文章数据访问对象。
type PostDAO struct {
	db *sql.DB
}

// NewPostDAO 创建文章 DAO。
func NewPostDAO(db *sql.DB) *PostDAO {
	return &PostDAO{db: db}
}

var (
	postDAOOnce sync.Once
	postDAORef  *PostDAO
	postDAOMu   sync.RWMutex
)

// InitPostDAO 注入全局默认 DAO 实例（幂等，重复调用以首次注入为准）。
func InitPostDAO(db *sql.DB) *PostDAO {
	postDAOOnce.Do(func() {
		postDAORef = NewPostDAO(db)
	})
	postDAOMu.RLock()
	defer postDAOMu.RUnlock()
	return postDAORef
}

// DefaultPostDAO 返回全局默认 DAO 实例，未初始化时返回 nil。
func DefaultPostDAO() *PostDAO {
	postDAOMu.RLock()
	defer postDAOMu.RUnlock()
	return postDAORef
}

// handle 返回底层连接，未初始化时返回 ErrDAOUnavailable。
func (d *PostDAO) handle() (*sql.DB, error) {
	if d == nil || d.db == nil {
		return nil, ErrDAOUnavailable
	}
	return d.db, nil
}

// Migrate 创建文章表及索引（幂等）。
func (d *PostDAO) Migrate(ctx context.Context) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	statements := []string{
		"CREATE TABLE IF NOT EXISTS " + PostTable + " ("
			"id INTEGER PRIMARY KEY AUTOINCREMENT,"
			"title TEXT NOT NULL,"
			"slug TEXT NOT NULL UNIQUE,"\n			"summary TEXT NOT NULL DEFAULT '',"
			"content TEXT NOT NULL DEFAULT '',"
			"cover_image TEXT NOT NULL DEFAULT '',"
			"tags TEXT NOT NULL DEFAULT '',"
			"status TEXT NOT NULL DEFAULT '" + PostStatusDraft + "',"
			"view_count INTEGER NOT NULL DEFAULT 0,"
			"published_at DATETIME,"
			"created_at DATETIME NOT NULL,"
			"updated_at DATETIME NOT NULL"
		")",
		"CREATE INDEX IF NOT EXISTS idx_posts_status ON " + PostTable + " (status)",
		"CREATE INDEX IF NOT EXISTS idx_posts_created_at ON " + PostTable + " (created_at)",
		"CREATE INDEX IF NOT EXISTS idx_posts_slug ON " + PostTable + " (slug)",
	}
	for _, stmt := range statements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("dao: migrate posts failed: %w", err)
		}
	}
	return nil
}

// Create 新增文章，成功后回填自增 ID。
func (d *PostDAO) Create(ctx context.Context, post *Post) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if post == nil {
		return fmt.Errorf("%w: post is nil", ErrInvalidPostInput)
	}

	now := time.Now()
	if post.Status == "" {
		post.Status = PostStatusDraft
	}
	if err := post.Validate(); err != nil {
		return err
	}
	if post.CreatedAt.IsZero() {
		post.CreatedAt = now
	}
	if post.UpdatedAt.IsZero() {
		post.UpdatedAt = now
	}
	if post.Status == PostStatusPublished && post.PublishedAt == nil {
		post.PublishedAt = &now
	}

	query := "INSERT INTO " + PostTable + " (title, slug, summary, content, cover_image, tags, status, view_count, published_at, created_at, updated_at)" +
		" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

	var published interface{}
	if post.PublishedAt != nil {
		published = *post.PublishedAt
	}

	result, err := db.ExecContext(ctx, query,
		post.Title,
		post.Slug,
		post.Summary,
		post.Content,
		post.CoverImage,
		JoinTags(post.Tags),
		post.Status,
		post.ViewCount,
		published,
		post.CreatedAt,
		post.UpdatedAt,
	)
	if err != nil {
		if isUniqueConstraintError(err) {
			return fmt.Errorf("%w: %s", ErrPostSlugExists, post.Slug)
		}
		return fmt.Errorf("dao: create post failed: %w", err)
	}

	id, err := result.LastInsertId()
	if err == nil && id > 0 {
		post.ID = id
	}
	return nil
}

// Update 全量更新文章可变字段。
func (d *PostDAO) Update(ctx context.Context, post *Post) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if post == nil || post.ID <= 0 {
		return fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}
	if post.Status == "" {
		post.Status = PostStatusDraft
	}
	if err := post.Validate(); err != nil {
		return err
	}

	query := "UPDATE " + PostTable + " SET title = ?, slug = ?, summary = ?, content = ?, cover_image = ?, tags = ?, status = ?, published_at = ?, updated_at = ? WHERE id = ?"

	var published interface{}
	if post.PublishedAt != nil {
		published = *post.PublishedAt
	}
	if post.UpdatedAt.IsZero() {
		post.UpdatedAt = time.Now()
	}

	result, err := db.ExecContext(ctx, query,
		post.Title,
		post.Slug,
		post.Summary,
		post.Content,
		post.CoverImage,
		JoinTags(post.Tags),
		post.Status,
		published,
		post.UpdatedAt,
		post.ID,
	)
	if err != nil {
		if isUniqueConstraintError(err) {
			return fmt.Errorf("%w: %s", ErrPostSlugExists, post.Slug)
		}
		return fmt.Errorf("dao: update post failed: %w", err)
	}

	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// Patch 按 PostPatch 部分更新文章字段。
func (d *PostDAO) Patch(ctx context.Context, id int64, patch PostPatch) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}
	if patch.IsEmpty() {
		return nil
	}

	sets := make([]string, 0, 9)
	args := make([]interface{}, 0, 10)

	if patch.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *patch.Title)
	}
	if patch.Slug != nil {
		sets = append(sets, "slug = ?")
		args = append(args, *patch.Slug)
	}
	if patch.Summary != nil {
		sets = append(sets, "summary = ?")
		args = append(args, *patch.Summary)
	}
	if patch.Content != nil {
		sets = append(sets, "content = ?")
		args = append(args, *patch.Content)
	}
	if patch.CoverImage != nil {
		sets = append(sets, "cover_image = ?")
		args = append(args, *patch.CoverImage)
	}
	if patch.Tags != nil {
		sets = append(sets, "tags = ?")
		args = append(args, JoinTags(*patch.Tags))
	}
	if patch.Status != nil {
		if !IsValidPostStatus(*patch.Status) {
			return fmt.Errorf("%w: %s", ErrInvalidPostStatus, *patch.Status)
		}
		sets = append(sets, "status = ?")
		args = append(args, *patch.Status)
	}
	if patch.PublishedAt != nil {
		sets = append(sets, "published_at = ?")
		args = append(args, *patch.PublishedAt)
	}

	sets = append(sets, "updated_at = ?")
	args = append(args, time.Now())
	args = append(args, id)

	query := "UPDATE " + PostTable + " SET " + strings.Join(sets, ", ") + " WHERE id = ?"

	result, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		if isUniqueConstraintError(err) {
			return ErrPostSlugExists
		}
		return fmt.Errorf("dao: patch post failed: %w", err)
	}

	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// Delete 删除文章。
func (d *PostDAO) Delete(ctx context.Context, id int64) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}

	result, err := db.ExecContext(ctx, "DELETE FROM "+PostTable+" WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("dao: delete post failed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// GetByID 按主键查询文章。
func (d *PostDAO) GetByID(ctx context.Context, id int64) (*Post, error) {
	db, err := d.handle()
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}

	query := "SELECT " + postSelectColumns + " FROM " + PostTable + " WHERE id = ? LIMIT 1"
	row := db.QueryRowContext(ctx, query, id)

	post, err := scanPost(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPostNotFound
		}
		return nil, fmt.Errorf("dao: get post by id failed: %w", err)
	}
	return &post, nil
}

// GetBySlug 按 slug 查询文章。
func (d *PostDAO) GetBySlug(ctx context.Context, slug string) (*Post, error) {
	db, err := d.handle()
	if err != nil {
		return nil, err
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, fmt.Errorf("%w: slug is required", ErrInvalidPostInput)
	}

	query := "SELECT " + postSelectColumns + " FROM " + PostTable + " WHERE slug = ? LIMIT 1"
	row := db.QueryRowContext(ctx, query, slug)

	post, err := scanPost(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPostNotFound
		}
		return nil, fmt.Errorf("dao: get post by slug failed: %w", err)
	}
	return &post, nil
}

// ExistsSlug 判断 slug 是否已被占用，excludeID > 0 时排除自身。
func (d *PostDAO) ExistsSlug(ctx context.Context, slug string, excludeID int64) (bool, error) {
	db, err := d.handle()
	if err != nil {
		return false, err
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return false, fmt.Errorf("%w: slug is required", ErrInvalidPostInput)
	}

	query := "SELECT COUNT(1) FROM " + PostTable + " WHERE slug = ?"
	args := []interface{}{slug}
	if excludeID > 0 {
		query += " AND id <> ?"
		args = append(args, excludeID)
	}

	var count int64
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return false, fmt.Errorf("dao: exists slug failed: %w", err)
	}
	return count > 0, nil
}

// List 分页查询文章列表。
func (d *PostDAO) List(ctx context.Context, q PostQuery) (*PostList, error) {
	db, err := d.handle()
	if err != nil {
		return nil, err
	}

	normalized, err := q.normalize()
	if err != nil {
		return nil, err
	}

	where := []string{"1 = 1"}
	args := make([]interface{}, 0, 6)

	if normalized.Keyword != "" {
		like := "%" + normalized.Keyword + "%"
		where = append(where, "(title LIKE ? OR summary LIKE ? OR content LIKE ?)")
		args = append(args, like, like, like)
	}
	if normalized.Status != "" {
		where = append(where, "status = ?")
		args = append(args, normalized.Status)
	}
	if normalized.Tag != "" {
		where = append(where, "(',' || tags || ',' LIKE ?)")
		args = append(args, "%"+TagSeparator+normalized.Tag+TagSeparator+"%")
	}

	whereClause := strings.Join(where, " AND ")

	var total int64
	countQuery := "SELECT COUNT(1) FROM " + PostTable + " WHERE " + whereClause
	if err := db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("dao: count posts failed: %w", err)
	}

	list := &PostList{
		Total:    total,
		Page:     normalized.Page,
		PageSize: normalized.PageSize,
		Items:    make([]Post, 0, normalized.PageSize),
	}
	if total == 0 {
		return list, nil
	}

	direction := "ASC"
	if normalized.Desc {
		direction = "DESC"
	}

	listQuery := "SELECT " + postSelectColumns + " FROM " + PostTable +
		" WHERE " + whereClause +
		" ORDER BY " + normalized.OrderBy + " " + direction + ", id DESC" +
		" LIMIT ? OFFSET ?"

	listArgs := append(append([]interface{}{}, args...), normalized.PageSize, normalized.offset())
	rows, err := db.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, fmt.Errorf("dao: list posts failed: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		post, err := scanPost(rows)
		if err != nil {
			return nil, fmt.Errorf("dao: scan post failed: %w", err)
		}
		list.Items = append(list.Items, post)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dao: iterate posts failed: %w", err)
	}
	return list, nil
}

// ListByStatus 按状态查询文章（按创建时间倒序）。
func (d *PostDAO) ListByStatus(ctx context.Context, status string, limit int) ([]Post, error) {
	return d.List(ctx, PostQuery{
		Status:   status,
		Page:     1,
		PageSize: limit,
		OrderBy:  "created_at",
		Desc:     true,
	})
}

// UpdateStatus 更新文章状态，首次发布时自动写入 published_at。
func (d *PostDAO) UpdateStatus(ctx context.Context, id int64, status string) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}
	if !IsValidPostStatus(status) {
		return fmt.Errorf("%w: %s", ErrInvalidPostStatus, status)
	}

	query := "UPDATE " + PostTable + " SET status = ?, published_at = COALESCE(published_at, ?), updated_at = ? WHERE id = ?"
	result, err := db.ExecContext(ctx, query, status, time.Now(), time.Now(), id)
	if err != nil {
		return fmt.Errorf("dao: update post status failed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// IncrementViewCount 浏览量 +1。
func (d *PostDAO) IncrementViewCount(ctx context.Context, id int64) error {
	db, err := d.handle()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("%w: valid post id is required", ErrInvalidPostInput)
	}

	result, err := db.ExecContext(ctx, "UPDATE "+PostTable+" SET view_count = view_count + 1 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("dao: increment view count failed: %w", err)
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return ErrPostNotFound
	}
	return nil
}

// CountByStatus 统计各状态文章数量。
func (d *PostDAO) CountByStatus(ctx context.Context) (map[string]int64, error) {
	db, err := d.handle()
	if err != nil {
		return nil, err
	}

	rows, err := db.QueryContext(ctx, "SELECT status, COUNT(1) FROM "+PostTable+" GROUP BY status")
	if err != nil {
		return nil, fmt.Errorf("dao: count posts by status failed: %w", err)
	}
	defer rows.Close()

	counts := map[string]int64{
		PostStatusDraft:     0,
		PostStatusPublished: 0,
		PostStatusArchived:  0,
	}
	for rows.Next() {
		var (
			status string
			count  int64
		)
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("dao: scan post status count failed: %w", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dao: iterate post status count failed: %w", err)
	}
	return counts, nil
}

// ListTags 聚合所有标签及其文章数量（按数量倒序，其次按标签名升序）。
func (d *PostDAO) ListTags(ctx context.Context) ([]TagCount, error) {
	db, err := d.handle()
	if err != nil {
		return nil, err
	}

	rows, err := db.QueryContext(ctx, "SELECT tags FROM "+PostTable+" WHERE tags <> ''")
	if err != nil {
		return nil, fmt.Errorf("dao: list tags failed: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int64)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("dao: scan tags failed: %w", err)
		}
		for _, tag := range SplitTags(raw) {
			counts[tag]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("dao: iterate tags failed: %w", err)
	}

	result := make([]TagCount, 0, len(counts))
	for tag, count := range counts {
		result = append(result, TagCount{Tag: tag, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count == result[j].Count {
			return result[i].Tag < result[j].Tag
		}
		return result[i].Count > result[j].Count
	})
	return result, nil
}

// ---------------------------------------------------------------------------
// 内部辅助
// ---------------------------------------------------------------------------

// rowScanner 抽象 *sql.Row 与 *sql.Rows 的公共 Scan 能力。
type rowScanner interface {
	Scan(dest ...interface{}) error
}

func scanPost(scanner rowScanner) (Post, error) {
	var (
		post                                            Post
		summary, content, coverImage, tags, status     sql.NullString
		published, createdAt, updatedAt                flexTime
	)

	err := scanner.Scan(
		&post.ID,
		&post.Title,
		&post.Slug,
		&summary,
		&content,
		&coverImage,
		&tags,
		&status,
		&post.ViewCount,
		&published,
		&createdAt,
		&updatedAt,
	)
	if err != nil {
		return Post{}, err
	}

	post.Summary = summary.String
	post.Content = content.String
	post.CoverImage = coverImage.String
	post.Tags = SplitTags(tags.String)

	if status.Valid && strings.TrimSpace(status.String) != "" {
		post.Status = strings.TrimSpace(status.String)
	} else {
		post.Status = PostStatusDraft
	}

	if published.Valid {
		value := published.Time()
		post.PublishedAt = &value
	}
	if createdAt.Valid {
		post.CreatedAt = createdAt.Time()
	}
	if updatedAt.Valid {
		post.UpdatedAt = updatedAt.Time()
	}
	return post, nil
}

// isUniqueConstraintError 判断错误是否为唯一约束冲突（兼容常见 SQLite 驱动）。
func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint failed") ||
		strings.Contains(message, "constraint failed: unique") ||
		strings.Contains(message, "uniqueness constraint") ||
		strings.Contains(message, "duplicate entry") ||
		strings.Contains(message, "sqlite_constraint_unique")
}
