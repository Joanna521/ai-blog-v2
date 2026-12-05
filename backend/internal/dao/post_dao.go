package dao

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// 文章状态常量
const (
	// PostStatusDraft 草稿
	PostStatusDraft = "draft"
	// PostStatusPublished 已发布
	PostStatusPublished = "published"
	// PostStatusArchived 已归档
	PostStatusArchived = "archived"
)

// 分页参数默认值
const (
	defaultPostPage     = 1
	defaultPostPageSize = 10
	maxPostPageSize     = 100
)

// likeEscape LIKE 查询的转义字符声明（SQLite / MySQL 均支持）
const likeEscape = ` ESCAPE '\'`

var (
	// ErrRecordNotFound 记录不存在
	ErrRecordNotFound = errors.New("dao: record not found")
	// ErrNilDB 数据库连接未初始化
	ErrNilDB = errors.New("dao: nil database connection")
	// ErrNilPost 传入的文章对象为空
	ErrNilPost = errors.New("dao: nil post")
)

// Post 文章实体。Content 保存 Markdown 原文，ContentHTML 保存渲染后的 HTML。
type Post struct {
	ID          uint64         `gorm:"primaryKey;autoIncrement" json:"id"`
	Title       string         `gorm:"type:varchar(200);not null;index" json:"title"`
	Slug        string         `gorm:"type:varchar(200);not null;uniqueIndex" json:"slug"`
	Summary     string         `gorm:"type:varchar(500);default:''" json:"summary"`
	Content     string         `gorm:"type:text;not null" json:"content"`
	ContentHTML string         `gorm:"type:text" json:"content_html"`
	CoverImage  string         `gorm:"type:varchar(500);default:''" json:"cover_image"`
	Tags        string         `gorm:"type:varchar(500);default:''" json:"tags"`
	Author      string         `gorm:"type:varchar(100);default:''" json:"author"`
	Status      string         `gorm:"type:varchar(20);not null;default:'draft';index" json:"status"`
	IsTop       bool           `gorm:"not null;default:false;index" json:"is_top"`
	ViewCount   int64          `gorm:"not null;default:0" json:"view_count"`
	WordCount   int64          `gorm:"not null;default:0" json:"word_count"`
	PublishedAt *time.Time     `json:"published_at"`
	CreatedAt   time.Time      `gorm:"index" json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名
func (Post) TableName() string {
	return "posts"
}

// TagList 将逗号分隔的标签串解析为切片（去空白、去重、保持顺序）
func (p *Post) TagList() []string {
	result := make([]string, 0)
	if p == nil {
		return result
	}
	seen := make(map[string]struct{})
	for _, item := range strings.Split(p.Tags, ",") {
		tag := strings.TrimSpace(item)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	return result
}

// SetTags 使用字符串切片重写标签字段
func (p *Post) SetTags(tags []string) {
	if p == nil {
		return
	}
	clean := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, item := range tags {
		tag := strings.TrimSpace(item)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		clean = append(clean, tag)
	}
	p.Tags = strings.Join(clean, ",")
}

// IsPublished 判断文章是否处于已发布状态
func (p *Post) IsPublished() bool {
	return p != nil && p.Status == PostStatusPublished
}

// validate 基础字段校验
func (p *Post) validate() error {
	if p == nil {
		return ErrNilPost
	}
	if strings.TrimSpace(p.Title) == "" {
		return errors.New("dao: post title is required")
	}
	if strings.TrimSpace(p.Content) == "" {
		return errors.New("dao: post content is required")
	}
	switch p.Status {
	case "", PostStatusDraft, PostStatusPublished, PostStatusArchived:
	default:
		return fmt.Errorf("dao: invalid post status %q", p.Status)
	}
	return nil
}

// PostQuery 文章列表查询条件
type PostQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Keyword  string `json:"keyword"`
	Status   string `json:"status"`
	Tag      string `json:"tag"`
	Author   string `json:"author"`
	OrderBy  string `json:"order_by"`
	Desc     bool   `json:"desc"`
}

// Normalize 修正分页与排序参数，保证不会生成非法 SQL
func (q *PostQuery) Normalize() {
	if q == nil {
		return
	}
	if q.Page < 1 {
		q.Page = defaultPostPage
	}
	if q.PageSize < 1 {
		q.PageSize = defaultPostPageSize
	}
	if q.PageSize > maxPostPageSize {
		q.PageSize = maxPostPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.Status = strings.TrimSpace(q.Status)
	q.Tag = strings.TrimSpace(q.Tag)
	q.Author = strings.TrimSpace(q.Author)
	switch strings.ToLower(strings.TrimSpace(q.OrderBy)) {
	case "id", "created_at", "updated_at", "published_at", "view_count", "word_count":
		q.OrderBy = strings.ToLower(strings.TrimSpace(q.OrderBy))
	default:
		q.OrderBy = "published_at"
	}
}

// Offset 计算分页偏移量
func (q *PostQuery) Offset() int {
	if q == nil {
		return 0
	}
	return (q.Page - 1) * q.PageSize
}

// PostPage 文章分页结果
type PostPage struct {
	Total    int64  `json:"total"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	Items    []Post `json:"items"`
}

// TagCount 标签统计项
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// PostStats 文章数量统计
type PostStats struct {
	Total     int64 `json:"total"`
	Published int64 `json:"published"`
	Draft     int64 `json:"draft"`
	Archived  int64 `json:"archived"`
}

// PostDAO 文章数据访问对象
type PostDAO struct {
	db *gorm.DB
}

// NewPostDAO 创建文章 DAO
func NewPostDAO(db *gorm.DB) *PostDAO {
	return &PostDAO{db: db}
}

// DB 返回底层 gorm 连接，供需要事务的场景复用
func (d *PostDAO) DB() *gorm.DB {
	if d == nil {
		return nil
	}
	return d.db
}

// AutoMigrate 迁移文章表结构
func (d *PostDAO) AutoMigrate(ctx context.Context) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	if err := d.db.WithContext(ctx).AutoMigrate(&Post{}); err != nil {
		return fmt.Errorf("dao: migrate posts failed: %w", err)
	}
	return nil
}

// Create 新增文章，主键与默认值回填到 post
func (d *PostDAO) Create(ctx context.Context, post *Post) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	if err := post.validate(); err != nil {
		return err
	}

	now := time.Now()
	post.Title = strings.TrimSpace(post.Title)
	post.Slug = strings.TrimSpace(post.Slug)
	if post.Slug == "" {
		post.Slug = slugify(post.Title)
	}
	if err := d.ensureSlugUnique(ctx, post.Slug, 0); err != nil {
		return err
	}
	if post.Status == "" {
		post.Status = PostStatusDraft
	}
	if post.Status == PostStatusPublished && post.PublishedAt == nil {
		post.PublishedAt = &now
	}
	if post.WordCount == 0 {
		post.WordCount = int64(len([]rune(post.Content)))
	}
	if post.CreatedAt.IsZero() {
		post.CreatedAt = now
	}
	post.UpdatedAt = now

	if err := d.db.WithContext(ctx).Create(post).Error; err != nil {
		return fmt.Errorf("dao: create post failed: %w", err)
	}
	return nil
}

// Update 按 ID 更新文章可变字段
func (d *PostDAO) Update(ctx context.Context, post *Post) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	if post == nil || post.ID == 0 {
		return errors.New("dao: post id is required")
	}
	if err := post.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(post.Slug) == "" {
		post.Slug = slugify(post.Title)
	}
	if err := d.ensureSlugUnique(ctx, post.Slug, post.ID); err != nil {
		return err
	}

	updates := map[string]interface{}{
		"title":        strings.TrimSpace(post.Title),
		"slug":         post.Slug,
		"summary":      post.Summary,
		"content":      post.Content,
		"content_html": post.ContentHTML,
		"cover_image":  post.CoverImage,
		"tags":         post.Tags,
		"author":       post.Author,
		"status":       post.Status,
		"is_top":       post.IsTop,
		"word_count":   post.WordCount,
		"published_at": post.PublishedAt,
		"updated_at":   time.Now(),
	}

	result := d.db.WithContext(ctx).Model(&Post{}).Where("id = ?", post.ID).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("dao: update post failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// Delete 软删除文章
func (d *PostDAO) Delete(ctx context.Context, id uint64) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	result := d.db.WithContext(ctx).Where("id = ?", id).Delete(&Post{})
	if result.Error != nil {
		return fmt.Errorf("dao: delete post failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// HardDelete 物理删除文章（含软删除记录）
func (d *PostDAO) HardDelete(ctx context.Context, id uint64) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	result := d.db.WithContext(ctx).Unscoped().Where("id = ?", id).Delete(&Post{})
	if result.Error != nil {
		return fmt.Errorf("dao: hard delete post failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// BatchDelete 批量软删除
func (d *PostDAO) BatchDelete(ctx context.Context, ids []uint64) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNilDB
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := d.db.WithContext(ctx).Where("id IN ?", ids).Delete(&Post{})
	if result.Error != nil {
		return 0, fmt.Errorf("dao: batch delete posts failed: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// GetByID 按主键查询
func (d *PostDAO) GetByID(ctx context.Context, id uint64) (*Post, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	var post Post
	if err := d.db.WithContext(ctx).Where("id = ?", id).First(&post).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, fmt.Errorf("dao: get post by id failed: %w", err)
	}
	return &post, nil
}

// GetBySlug 按 slug 查询
func (d *PostDAO) GetBySlug(ctx context.Context, slug string) (*Post, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, errors.New("dao: post slug is required")
	}
	var post Post
	if err := d.db.WithContext(ctx).Where("slug = ?", slug).First(&post).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrRecordNotFound
		}
		return nil, fmt.Errorf("dao: get post by slug failed: %w", err)
	}
	return &post, nil
}

// List 分页查询文章列表
func (d *PostDAO) List(ctx context.Context, query *PostQuery) (*PostPage, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	if query == nil {
		query = &PostQuery{}
	}
	query.Normalize()

	tx := d.db.WithContext(ctx).Model(&Post{})
	tx = applyPostFilters(tx, query)

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, fmt.Errorf("dao: count posts failed: %w", err)
	}

	page := &PostPage{
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
		Items:    make([]Post, 0, query.PageSize),
	}
	if total == 0 {
		return page, nil
	}

	direction := "DESC"
	if !query.Desc {
		direction = "ASC"
	}
	order := fmt.Sprintf("%s %s, id %s", query.OrderBy, direction, direction)

	if err := tx.Order(order).Limit(query.PageSize).Offset(query.Offset()).Find(&page.Items).Error; err != nil {
		return nil, fmt.Errorf("dao: list posts failed: %w", err)
	}
	return page, nil
}

// Count 统计满足条件的文章数量
func (d *PostDAO) Count(ctx context.Context, query *PostQuery) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNilDB
	}
	if query == nil {
		query = &PostQuery{}
	}
	query.Normalize()

	tx := d.db.WithContext(ctx).Model(&Post{})
	tx = applyPostFilters(tx, query)

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return 0, fmt.Errorf("dao: count posts failed: %w", err)
	}
	return total, nil
}

// IncrementViewCount 浏览量 +1
func (d *PostDAO) IncrementViewCount(ctx context.Context, id uint64) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	result := d.db.WithContext(ctx).
		Model(&Post{}).
		Where("id = ?", id).
		UpdateColumn("view_count", gorm.Expr("view_count + ?", 1))
	if result.Error != nil {
		return fmt.Errorf("dao: increment view count failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// UpdateStatus 修改文章状态，发布时自动补齐发布时间
func (d *PostDAO) UpdateStatus(ctx context.Context, id uint64, status string) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	status = strings.TrimSpace(status)
	switch status {
	case PostStatusDraft, PostStatusPublished, PostStatusArchived:
	default:
		return fmt.Errorf("dao: invalid post status %q", status)
	}

	updates := map[string]interface{}{
		"status":     status,
		"updated_at": time.Now(),
	}
	if status == PostStatusPublished {
		updates["published_at"] = gorm.Expr("COALESCE(published_at, ?)", time.Now())
	}

	result := d.db.WithContext(ctx).Model(&Post{}).Where("id = ?", id).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("dao: update post status failed: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrRecordNotFound
	}
	return nil
}

// SlugExists 判断 slug 是否已被占用，excludeID 为 0 表示不排除任何记录
func (d *PostDAO) SlugExists(ctx context.Context, slug string, excludeID uint64) (bool, error) {
	if d == nil || d.db == nil {
		return false, ErrNilDB
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return false, nil
	}
	tx := d.db.WithContext(ctx).Model(&Post{}).Where("slug = ?", slug)
	if excludeID > 0 {
		tx = tx.Where("id <> ?", excludeID)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return false, fmt.Errorf("dao: check slug exists failed: %w", err)
	}
	return total > 0, nil
}

// ListTags 统计已发布文章的标签使用情况
func (d *PostDAO) ListTags(ctx context.Context, limit int) ([]TagCount, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	var posts []Post
	if err := d.db.WithContext(ctx).
		Model(&Post{}).
		Where("status = ?", PostStatusPublished).
		Order("id ASC").
		Find(&posts).Error; err != nil {
		return nil, fmt.Errorf("dao: list post tags failed: %w", err)
	}

	counter := make(map[string]int64)
	for i := range posts {
		for _, tag := range posts[i].TagList() {
			counter[tag]++
		}
	}

	result := make([]TagCount, 0, len(counter))
	for tag, count := range counter {
		result = append(result, TagCount{Tag: tag, Count: count})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count == result[j].Count {
			return result[i].Tag < result[j].Tag
		}
		return result[i].Count > result[j].Count
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

// ListPublishedSlugs 返回全部已发布文章的 slug，供 sitemap 使用
func (d *PostDAO) ListPublishedSlugs(ctx context.Context) ([]string, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	var slugs []string
	if err := d.db.WithContext(ctx).
		Model(&Post{}).
		Where("status = ?", PostStatusPublished).
		Order("published_at DESC").
		Pluck("slug", &slugs).Error; err != nil {
		return nil, fmt.Errorf("dao: list published slugs failed: %w", err)
	}
	return slugs, nil
}

// Stats 统计各状态文章数量
func (d *PostDAO) Stats(ctx context.Context) (*PostStats, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	type row struct {
		Status string
		Total  int64
	}
	var rows []row
	if err := d.db.WithContext(ctx).
		Model(&Post{}).
		Select("status, COUNT(*) AS total").
		Group("status").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("dao: stats posts failed: %w", err)
	}

	stats := &PostStats{}
	for _, item := range rows {
		stats.Total += item.Total
		switch item.Status {
		case PostStatusPublished:
			stats.Published = item.Total
		case PostStatusDraft:
			stats.Draft = item.Total
		case PostStatusArchived:
			stats.Archived = item.Total
		}
	}
	return stats, nil
}

// applyPostFilters 将查询条件应用到 gorm 语句上
func applyPostFilters(tx *gorm.DB, query *PostQuery) *gorm.DB {
	if tx == nil || query == nil {
		return tx
	}
	if query.Keyword != "" {
		like := "%" + escapeLike(query.Keyword) + "%"
		tx = tx.Where(
			"title LIKE ?"+likeEscape+" OR summary LIKE ?"+likeEscape+" OR content LIKE ?"+likeEscape,
			like, like, like,
		)
	}
	if query.Status != "" {
		tx = tx.Where("status = ?", query.Status)
	}
	if query.Tag != "" {
		tx = tx.Where("tags LIKE ?"+likeEscape, "%"+escapeLike(query.Tag)+"%")
	}
	if query.Author != "" {
		tx = tx.Where("author = ?", query.Author)
	}
	return tx
}

// escapeLike 转义 LIKE 通配符
func escapeLike(input string) string {
	replacer := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_")
	return replacer.Replace(input)
}

// ensureSlugUnique 保证 slug 唯一，冲突时自动追加数字后缀
func (d *PostDAO) ensureSlugUnique(ctx context.Context, slug string, excludeID uint64) error {
	base := strings.TrimSpace(slug)
	if base == "" {
		base = fmt.Sprintf("post-%d", time.Now().UnixNano())
	}
	candidate := base
	for i := 1; i <= 100; i++ {
		exists, err := d.SlugExists(ctx, candidate, excludeID)
		if err != nil {
			return err
		}
		if !exists {
			break
		}
		candidate = fmt.Sprintf("%s-%d", base, i+1)
		if i == 100 {
			return errors.New("dao: cannot generate unique post slug")
		}
	}
	if excludeID > 0 {
		if err := d.db.WithContext(ctx).Model(&Post{}).Where("id = ?", excludeID).UpdateColumn("slug", candidate).Error; err != nil {
			return fmt.Errorf("dao: sync post slug failed: %w", err)
		}
	}
	return nil
}

// slugify 由标题生成 URL 友好的 slug，保留中文与字母数字
func slugify(input string) string {
	var builder strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(input)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if builder.Len() > 0 && !lastDash {
			builder.WriteRune('-')
			lastDash = true
		}
	}
	result := strings.Trim(builder.String(), "-")
	if result == "" {
		result = fmt.Sprintf("post-%d", time.Now().UnixNano())
	}
	return result
}
