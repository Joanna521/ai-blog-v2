package dao

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	// CommentTableName 评论表名。
	CommentTableName = "comments"

	// CommentStatusNormal 正常展示的评论。
	CommentStatusNormal = 0
	// CommentStatusHidden 已隐藏（博主屏蔽 / 敏感词拦截）。
	CommentStatusHidden = 1

	// CommentMaxContentLength 评论内容最大字符数。
	CommentMaxContentLength = 2000
	// CommentMaxAuthorNameLength 评论人昵称最大字符数。
	CommentMaxAuthorNameLength = 64
	// CommentMaxEmailLength 评论人邮箱最大字符数。
	CommentMaxEmailLength = 128

	// AnonymousCommentName 未登录访客的默认昵称。
	AnonymousCommentName = "匿名"

	defaultCommentPageSize = 20
	maxCommentPageSize     = 100
)

var (
	// ErrCommentNotFound 评论不存在。
	ErrCommentNotFound = errors.New("comment not found")
	// ErrCommentEmptyContent 评论内容为空。
	ErrCommentEmptyContent = errors.New("comment content must not be empty")
	// ErrCommentContentTooLong 评论内容超长。
	ErrCommentContentTooLong = errors.New("comment content is too long")
	// ErrNilCommentPayload 传入的评论对象为空。
	ErrNilCommentPayload = errors.New("comment payload is nil")
	// ErrNilDB 未初始化数据库连接。
	ErrNilDB = errors.New("comment dao: gorm db is nil")
)

// Comment 博客评论实体。支持一级回复：ParentID 指向被回复的评论，
// RootID 指向根评论，便于按文章聚合与树形渲染。
type Comment struct {
	ID          uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	ArticleID   uint64    `gorm:"column:article_id;index;not null;default:0" json:"article_id"`
	ParentID    uint64    `gorm:"column:parent_id;index;not null;default:0" json:"parent_id"`
	RootID      uint64    `gorm:"column:root_id;index;not null;default:0" json:"root_id"`
	AuthorID    uint64    `gorm:"column:author_id;index;not null;default:0" json:"author_id"`
	AuthorName  string    `gorm:"column:author_name;type:varchar(64);not null;default:''" json:"author_name"`
	AuthorEmail string    `gorm:"column:author_email;type:varchar(128);not null;default:''" json:"author_email"`
	Content     string    `gorm:"column:content;type:text;not null" json:"content"`
	IPAddress   string    `gorm:"column:ip_address;type:varchar(64);not null;default:''" json:"ip_address"`
	UserAgent   string    `gorm:"column:user_agent;type:varchar(255);not null;default:''" json:"user_agent"`
	Status      int       `gorm:"column:status;index;not null;default:0" json:"status"`
	CreatedAt   time.Time `gorm:"column:created_at;index" json:"created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at" json:"updated_at"`

	// Children 非持久化字段，仅用于向前端输出两级树结构。
	Children []*Comment `gorm:"-" json:"children,omitempty"`
}

// TableName 指定 GORM 表名。
func (Comment) TableName() string {
	return CommentTableName
}

// CommentQuery 评论列表查询条件。
type CommentQuery struct {
	ArticleID uint64 // 按文章过滤，0 表示不过滤
	AuthorID  uint64 // 按作者过滤，0 表示不过滤
	ParentID  *uint64
	RootID    uint64
	Keyword   string // 模糊匹配 content / author_name
	Status    *int   // nil 表示不过滤
	Page      int
	PageSize  int
	OrderDesc bool // true: 新评论在前
}

// normalize 修正非法分页参数与关键字。
func (q *CommentQuery) normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = defaultCommentPageSize
	}
	if q.PageSize > maxCommentPageSize {
		q.PageSize = maxCommentPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
}

// offset 计算分页偏移量。
func (q *CommentQuery) offset() int {
	return (q.Page - 1) * q.PageSize
}

// CommentDAO 评论数据访问对象。
type CommentDAO struct {
	db *gorm.DB
}

// NewCommentDAO 创建评论 DAO。
func NewCommentDAO(db *gorm.DB) *CommentDAO {
	return &CommentDAO{db: db}
}

// DB 暴露底层连接，便于与其它 DAO 共享事务。
func (d *CommentDAO) DB() *gorm.DB {
	if d == nil {
		return nil
	}
	return d.db
}

// WithTx 返回绑定到指定事务的评论 DAO。
func (d *CommentDAO) WithTx(tx *gorm.DB) *CommentDAO {
	if tx == nil {
		return d
	}
	return &CommentDAO{db: tx}
}

// ready 校验 DAO 是否可用。
func (d *CommentDAO) ready() error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	return nil
}

// AutoMigrate 自动建表与建索引。
func (d *CommentDAO) AutoMigrate(ctx context.Context) error {
	if err := d.ready(); err != nil {
		return err
	}
	if err := d.db.WithContext(ctx).AutoMigrate(&Comment{}); err != nil {
		return fmt.Errorf("comment dao: auto migrate: %w", err)
	}
	return nil
}

// Create 新增评论，成功后回填自增主键与 RootID。
func (d *CommentDAO) Create(ctx context.Context, comment *Comment) error {
	if err := d.ready(); err != nil {
		return err
	}
	if comment == nil {
		return ErrNilCommentPayload
	}

	comment.Content = strings.TrimSpace(comment.Content)
	if comment.Content == "" {
		return ErrCommentEmptyContent
	}
	if len([]rune(comment.Content)) > CommentMaxContentLength {
		return ErrCommentContentTooLong
	}

	comment.AuthorName = strings.TrimSpace(comment.AuthorName)
	if comment.AuthorName == "" {
		comment.AuthorName = AnonymousCommentName
	}
	if nameRunes := []rune(comment.AuthorName); len(nameRunes) > CommentMaxAuthorNameLength {
		comment.AuthorName = string(nameRunes[:CommentMaxAuthorNameLength])
	}

	comment.AuthorEmail = strings.TrimSpace(comment.AuthorEmail)
	if emailRunes := []rune(comment.AuthorEmail); len(emailRunes) > CommentMaxEmailLength {
		comment.AuthorEmail = string(emailRunes[:CommentMaxEmailLength])
	}

	if comment.Status != CommentStatusHidden {
		comment.Status = CommentStatusNormal
	}

	// 回复场景：校验父评论并继承其 RootID，避免多级嵌套。
	if comment.ParentID > 0 {
		parent, err := d.FindByID(ctx, comment.ParentID)
		if err != nil {
			return err
		}
		comment.ParentID = parent.ID
		if parent.RootID > 0 {
			comment.RootID = parent.RootID
		} else {
			comment.RootID = parent.ID
		}
		comment.ArticleID = parent.ArticleID
	}

	now := time.Now()
	comment.CreatedAt = now
	comment.UpdatedAt = now

	if err := d.db.WithContext(ctx).Create(comment).Error; err != nil {
		return fmt.Errorf("comment dao: create comment: %w", err)
	}

	// 根评论的 RootID 即自身 ID，插入后回填一次。
	if comment.RootID == 0 {
		comment.RootID = comment.ID
		if err := d.db.WithContext(ctx).
			Model(&Comment{}).
			Where("id = ?", comment.ID).
			Update("root_id", comment.RootID).Error; err != nil {
			return fmt.Errorf("comment dao: backfill root_id: %w", err)
		}
	}
	return nil
}

// FindByID 按主键查询评论。
func (d *CommentDAO) FindByID(ctx context.Context, id uint64) (*Comment, error) {
	if err := d.ready(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, ErrCommentNotFound
	}
	var comment Comment
	if err := d.db.WithContext(ctx).Where("id = ?", id).First(&comment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCommentNotFound
		}
		return nil, fmt.Errorf("comment dao: find comment %d: %w", id, err)
	}
	return &comment, nil
}

// FindByIDWithStatus 按主键查询并校验状态（用于博主管理后台）。
func (d *CommentDAO) FindByIDWithStatus(ctx context.Context, id uint64, status int) (*Comment, error) {
	comment, err := d.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if comment.Status != status {
		return nil, ErrCommentNotFound
	}
	return comment, nil
}

// List 分页查询评论列表，返回数据与总数。
func (d *CommentDAO) List(ctx context.Context, q CommentQuery) ([]Comment, int64, error) {
	if err := d.ready(); err != nil {
		return nil, 0, err
	}
	q.normalize()

	base := d.db.WithContext(ctx).Model(&Comment{})
	if q.ArticleID > 0 {
		base = base.Where("article_id = ?", q.ArticleID)
	}
	if q.AuthorID > 0 {
		base = base.Where("author_id = ?", q.AuthorID)
	}
	if q.ParentID != nil {
		base = base.Where("parent_id = ?", *q.ParentID)
	}
	if q.RootID > 0 {
		base = base.Where("root_id = ?", q.RootID)
	}
	if q.Status != nil {
		base = base.Where("status = ?", *q.Status)
	}
	if q.Keyword != "" {
		like := "%" + q.Keyword + "%"
		base = base.Where("content LIKE ? OR author_name LIKE ?", like, like)
	}

	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("comment dao: count comments: %w", err)
	}
	if total == 0 {
		return []Comment{}, 0, nil
	}

	order := "created_at ASC"
	if q.OrderDesc {
		order = "created_at DESC, id DESC"
	}

	list := make([]Comment, 0, q.PageSize)
	if err := base.Session(&gorm.Session{}).
		Order(order).
		Offset(q.offset()).
		Limit(q.PageSize).
		Find(&list).Error; err != nil {
		return nil, 0, fmt.Errorf("comment dao: list comments: %w", err)
	}
	return list, total, nil
}

// ListByArticle 返回某篇文章下指定状态的全部评论（平铺、按时间升序）。
func (d *CommentDAO) ListByArticle(ctx context.Context, articleID uint64, status int) ([]Comment, error) {
	if err := d.ready(); err != nil {
		return nil, err
	}
	if articleID == 0 {
		return []Comment{}, nil
	}
	list := make([]Comment, 0)
	if err := d.db.WithContext(ctx).
		Where("article_id = ? AND status = ?", articleID, status).
		Order("created_at ASC, id ASC").
		Find(&list).Error; err != nil {
		return nil, fmt.Errorf("comment dao: list comments by article %d: %w", articleID, err)
	}
	return list, nil
}

// ListTreeByArticle 返回某篇文章的评论树（根评论 + 回复）。
func (d *CommentDAO) ListTreeByArticle(ctx context.Context, articleID uint64) ([]Comment, error) {
	list, err := d.ListByArticle(ctx, articleID, CommentStatusNormal)
	if err != nil {
		return nil, err
	}
	return BuildCommentTree(list), nil
}

// ListRecent 返回全站最近的评论，用于首页“最新评论”侧栏。
func (d *CommentDAO) ListRecent(ctx context.Context, limit int) ([]Comment, error) {
	if err := d.ready(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultCommentPageSize
	}
	if limit > maxCommentPageSize {
		limit = maxCommentPageSize
	}
	list := make([]Comment, 0, limit)
	if err := d.db.WithContext(ctx).
		Where("status = ?", CommentStatusNormal).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&list).Error; err != nil {
		return nil, fmt.Errorf("comment dao: list recent comments: %w", err)
	}
	return list, nil
}

// BuildCommentTree 将平铺评论组装成两级树；找不到父节点的回复提升为根评论。
func BuildCommentTree(list []Comment) []Comment {
	index := make(map[uint64]int, len(list))
	for i := range list {
		list[i].Children = nil
		index[list[i].ID] = i
	}

	roots := make([]Comment, 0, len(list))
	for i := range list {
		item := list[i]
		if item.ParentID == 0 {
			roots = append(roots, item)
			continue
		}
		parentIdx, ok := index[item.ParentID]
		if !ok {
			roots = append(roots, item)
			continue
		}
		child := list[i]
		roots[parentIdx].Children = append(roots[parentIdx].Children, &child)
	}
	return roots
}

// Update 局部更新评论（仅更新非零值字段）。
func (d *CommentDAO) Update(ctx context.Context, comment *Comment) error {
	if err := d.ready(); err != nil {
		return err
	}
	if comment == nil || comment.ID == 0 {
		return ErrNilCommentPayload
	}

	updates := make(map[string]interface{}, 4)
	if content := strings.TrimSpace(comment.Content); content != "" {
		if len([]rune(content)) > CommentMaxContentLength {
			return ErrCommentContentTooLong
		}
		updates["content"] = content
	}
	if name := strings.TrimSpace(comment.AuthorName); name != "" {
		if nameRunes := []rune(name); len(nameRunes) > CommentMaxAuthorNameLength {
			name = string(nameRunes[:CommentMaxAuthorNameLength])
		}
		updates["author_name"] = name
	}
	if comment.Status == CommentStatusNormal || comment.Status == CommentStatusHidden {
		updates["status"] = comment.Status
	}
	if len(updates) == 0 {
		return nil
	}
	updates["updated_at"] = time.Now()

	result := d.db.WithContext(ctx).Model(&Comment{}).Where("id = ?", comment.ID).Updates(updates)
	if result.Error != nil {
		return fmt.Errorf("comment dao: update comment %d: %w", comment.ID, result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrCommentNotFound
	}
	return nil
}

// UpdateStatus 更新评论显示状态（0 正常 / 1 隐藏）。
func (d *CommentDAO) UpdateStatus(ctx context.Context, id uint64, status int) error {
	if status != CommentStatusNormal && status != CommentStatusHidden {
		status = CommentStatusNormal
	}
	return d.Update(ctx, &Comment{ID: id, Status: status})
}

// Delete 删除单条评论，同时删除其下所有回复。
func (d *CommentDAO) Delete(ctx context.Context, id uint64) error {
	if err := d.ready(); err != nil {
		return err
	}
	if id == 0 {
		return ErrCommentNotFound
	}
	result := d.db.WithContext(ctx).
		Where("id = ? OR parent_id = ? OR root_id = ?", id, id, id).
		Delete(&Comment{})
	if result.Error != nil {
		return fmt.Errorf("comment dao: delete comment %d: %w", id, result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrCommentNotFound
	}
	return nil
}

// DeleteByArticle 删除某篇文章下的全部评论。
func (d *CommentDAO) DeleteByArticle(ctx context.Context, articleID uint64) error {
	if err := d.ready(); err != nil {
		return err
	}
	if articleID == 0 {
		return nil
	}
	if err := d.db.WithContext(ctx).
		Where("article_id = ?", articleID).
		Unscoped().
		Delete(&Comment{}).Error; err != nil {
		return fmt.Errorf("comment dao: delete comments by article %d: %w", articleID, err)
	}
	return nil
}

// DeleteByAuthor 删除某位作者的全部评论（注销 / 封禁时使用）。
func (d *CommentDAO) DeleteByAuthor(ctx context.Context, authorID uint64) error {
	if err := d.ready(); err != nil {
		return err
	}
	if authorID == 0 {
		return nil
	}
	if err := d.db.WithContext(ctx).
		Where("author_id = ?", authorID).
		Unscoped().
		Delete(&Comment{}).Error; err != nil {
		return fmt.Errorf("comment dao: delete comments by author %d: %w", authorID, err)
	}
	return nil
}

// CountByArticle 统计某篇文章的评论数量。
func (d *CommentDAO) CountByArticle(ctx context.Context, articleID uint64, status int) (int64, error) {
	if err := d.ready(); err != nil {
		return 0, err
	}
	var total int64
	if err := d.db.WithContext(ctx).
		Model(&Comment{}).
		Where("article_id = ? AND status = ?", articleID, status).
		Count(&total).Error; err != nil {
		return 0, fmt.Errorf("comment dao: count comments by article %d: %w", articleID, err)
	}
	return total, nil
}

// CountByArticleIDs 批量统计多篇文章的评论数量，供文章列表页一次性加载。
func (d *CommentDAO) CountByArticleIDs(ctx context.Context, articleIDs []uint64) (map[uint64]int64, error) {
	result := make(map[uint64]int64, len(articleIDs))
	if err := d.ready(); err != nil {
		return nil, err
	}
	if len(articleIDs) == 0 {
		return result, nil
	}

	type countRow struct {
		ArticleID uint64 `gorm:"column:article_id"`
		Total     int64  `gorm:"column:total"`
	}

	rows := make([]countRow, 0, len(articleIDs))
	if err := d.db.WithContext(ctx).
		Model(&Comment{}).
		Select("article_id, COUNT(*) AS total").
		Where("article_id IN ? AND status = ?", articleIDs, CommentStatusNormal).
		Group("article_id").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("comment dao: count comments by article ids: %w", err)
	}
	for _, row := range rows {
		result[row.ArticleID] = row.Total
	}
	return result, nil
}
