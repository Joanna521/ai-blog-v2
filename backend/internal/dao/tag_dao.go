package dao

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

// -----------------------------------------------------------------------------
// 错误定义
// -----------------------------------------------------------------------------

var (
	// ErrTagNotFound 表示指定标签不存在
	ErrTagNotFound = errors.New("dao: tag not found")
	// ErrTagDuplicated 表示标签名称或 slug 已存在
	ErrTagDuplicated = errors.New("dao: tag already exists")
	// ErrInvalidTag 表示标签参数非法
	ErrInvalidTag = errors.New("dao: invalid tag")
	// ErrNilDB 表示 DAO 尚未初始化数据库连接
	ErrNilDB = errors.New("dao: gorm db is not initialized")
)

// -----------------------------------------------------------------------------
// 常量
// -----------------------------------------------------------------------------

const (
	// TableTag 标签主表
	TableTag = "tags"
	// TableArticleTag 文章-标签关联表（由文章模块维护，此处仅做统计查询）
	TableArticleTag = "article_tags"

	// TagNameMaxLen 标签名称最大长度（按字符数计算）
	TagNameMaxLen = 64
	// TagSlugMaxLen 标签 slug 最大长度
	TagSlugMaxLen = 80
	// TagColorMaxLen 标签颜色值最大长度，例如 #409EFF
	TagColorMaxLen = 16

	// DefaultTagPageSize 默认分页大小
	DefaultTagPageSize = 20
	// MaxTagPageSize 最大分页大小
	MaxTagPageSize = 100

	// slugSuffixMaxRetry slug 冲突时的最大重试次数
	slugSuffixMaxRetry = 500
)

var (
	// tagNonSlugRe 非 slug 合法字符（保留数字、英文、中文），统一替换为 -
	tagNonSlugRe = regexp.MustCompile("[^0-9a-zA-Z\u4e00-\u9fa5]+")
	// tagMultiDashRe 连续的 - 合并为一个
	tagMultiDashRe = regexp.MustCompile("-{2,}")
)

// -----------------------------------------------------------------------------
// 模型
// -----------------------------------------------------------------------------

// Tag 博客标签
type Tag struct {
	ID        int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	Name      string         `gorm:"column:name;type:varchar(64);not null;uniqueIndex:uk_tags_name" json:"name"`
	Slug      string         `gorm:"column:slug;type:varchar(80);not null;uniqueIndex:uk_tags_slug" json:"slug"`
	Color     string         `gorm:"column:color;type:varchar(16)" json:"color"`
	Sort      int            `gorm:"column:sort;not null;default:0" json:"sort"`
	CreatedAt time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	// PostCount 关联文章数量，非数据库字段，由 CountPosts 填充
	PostCount int64 `gorm:"-" json:"post_count"`
}

// TableName 指定表名
func (Tag) TableName() string { return TableTag }

// Validate 校验标签字段合法性
func (t *Tag) Validate() error {
	if t == nil {
		return ErrInvalidTag
	}

	name := strings.TrimSpace(t.Name)
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidTag)
	}
	if len([]rune(name)) > TagNameMaxLen {
		return fmt.Errorf("%w: name length exceeds %d", ErrInvalidTag, TagNameMaxLen)
	}

	slug := strings.TrimSpace(t.Slug)
	if slug != "" && len([]rune(slug)) > TagSlugMaxLen {
		return fmt.Errorf("%w: slug length exceeds %d", ErrInvalidTag, TagSlugMaxLen)
	}

	if len([]rune(strings.TrimSpace(t.Color))) > TagColorMaxLen {
		return fmt.Errorf("%w: color length exceeds %d", ErrInvalidTag, TagColorMaxLen)
	}

	return nil
}

// TagQuery 标签列表查询条件
type TagQuery struct {
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	OrderBy  string `json:"order_by"`
}

// Normalize 补全分页参数，避免非法值
func (q *TagQuery) Normalize() {
	if q == nil {
		return
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = DefaultTagPageSize
	}
	if q.PageSize > MaxTagPageSize {
		q.PageSize = MaxTagPageSize
	}
}

// -----------------------------------------------------------------------------
// DAO
// -----------------------------------------------------------------------------

// TagDAO 标签数据访问对象
type TagDAO struct {
	db *gorm.DB
}

// NewTagDAO 创建标签 DAO
func NewTagDAO(db *gorm.DB) *TagDAO {
	return &TagDAO{db: db}
}

var (
	tagDAOMu     sync.RWMutex
	tagDAOShared *TagDAO
)

// InitTagDAO 初始化全局共享的 TagDAO（幂等，重复调用返回首个实例）
func InitTagDAO(db *gorm.DB) *TagDAO {
	tagDAOMu.Lock()
	defer tagDAOMu.Unlock()
	if tagDAOShared == nil {
		tagDAOShared = NewTagDAO(db)
	}
	return tagDAOShared
}

// TagDAOInstance 获取全局 TagDAO，未初始化时返回 nil
func TagDAOInstance() *TagDAO {
	tagDAOMu.RLock()
	defer tagDAOMu.RUnlock()
	return tagDAOShared
}

// ResetTagDAO 重置全局实例（主要供测试使用）
func ResetTagDAO() {
	tagDAOMu.Lock()
	defer tagDAOMu.Unlock()
	tagDAOShared = nil
}

// DB 暴露底层连接，便于与其它 DAO 复用事务
func (d *TagDAO) DB() *gorm.DB {
	if d == nil {
		return nil
	}
	return d.db
}

// AutoMigrate 自动迁移标签表结构
func (d *TagDAO) AutoMigrate() error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	if err := d.db.AutoMigrate(&Tag{}); err != nil {
		return fmt.Errorf("dao: automigrate tag failed: %w", err)
	}
	return nil
}

// Ping 检查数据库连通性
func (d *TagDAO) Ping(ctx context.Context) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	ctx = withContext(ctx)
	if err := d.db.WithContext(ctx).Exec("SELECT 1").Error; err != nil {
		return fmt.Errorf("dao: ping tag db failed: %w", err)
	}
	return nil
}

// -----------------------------------------------------------------------------
// 查询
// -----------------------------------------------------------------------------

// List 分页查询标签
func (d *TagDAO) List(ctx context.Context, q TagQuery) ([]Tag, int64, error) {
	if d == nil || d.db == nil {
		return nil, 0, ErrNilDB
	}
	ctx = withContext(ctx)

	query := q
	query.Normalize()

	base := d.db.WithContext(ctx).Model(&Tag{})

	keyword := strings.TrimSpace(query.Keyword)
	if keyword != "" {
		like := "%" + escapeLikeKeyword(keyword) + "%"
		base = base.Where("name LIKE ? ESCAPE '\\' OR slug LIKE ? ESCAPE '\\'", like, like)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("dao: count tags failed: %w", err)
	}

	if total == 0 {
		return []Tag{}, 0, nil
	}

	items := make([]Tag, 0, query.PageSize)
	if err := base.
		Order(safeOrderClause(query.OrderBy)).
		Offset((query.Page - 1) * query.PageSize).
		Limit(query.PageSize).
		Find(&items).Error; err != nil {
		return nil, 0, fmt.Errorf("dao: list tags failed: %w", err)
	}

	return items, total, nil
}

// ListAll 查询全部标签（用于前端下拉、标签云）
func (d *TagDAO) ListAll(ctx context.Context) ([]Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	ctx = withContext(ctx)

	items := make([]Tag, 0)
	if err := d.db.WithContext(ctx).
		Order("sort asc, id asc").
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("dao: list all tags failed: %w", err)
	}
	return items, nil
}

// ListByIDs 按 ID 集合查询标签，返回顺序与入参一致
func (d *TagDAO) ListByIDs(ctx context.Context, ids []int64) ([]Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	ctx = withContext(ctx)

	ids = normalizeIDs(ids)
	if len(ids) == 0 {
		return []Tag{}, nil
	}

	items := make([]Tag, 0, len(ids))
	if err := d.db.WithContext(ctx).
		Where("id IN ?", ids).
		Order("sort asc, id asc").
		Find(&items).Error; err != nil {
		return nil, fmt.Errorf("dao: list tags by ids failed: %w", err)
	}
	return items, nil
}

// GetByID 按主键查询标签
func (d *TagDAO) GetByID(ctx context.Context, id int64) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	if id <= 0 {
		return nil, fmt.Errorf("%w: invalid id %d", ErrInvalidTag, id)
	}
	ctx = withContext(ctx)

	var tag Tag
	if err := d.db.WithContext(ctx).Where("id = ?", id).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTagNotFound
		}
		return nil, fmt.Errorf("dao: get tag by id failed: %w", err)
	}
	return &tag, nil
}

// GetBySlug 按 slug 查询标签
func (d *TagDAO) GetBySlug(ctx context.Context, slug string) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, fmt.Errorf("%w: slug is required", ErrInvalidTag)
	}
	ctx = withContext(ctx)

	var tag Tag
	if err := d.db.WithContext(ctx).Where("slug = ?", slug).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTagNotFound
		}
		return nil, fmt.Errorf("dao: get tag by slug failed: %w", err)
	}
	return &tag, nil
}

// GetByName 按名称精确查询标签
func (d *TagDAO) GetByName(ctx context.Context, name string) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrInvalidTag)
	}
	ctx = withContext(ctx)

	var tag Tag
	if err := d.db.WithContext(ctx).Where("name = ?", name).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTagNotFound
		}
		return nil, fmt.Errorf("dao: get tag by name failed: %w", err)
	}
	return &tag, nil
}

// Count 统计标签总数
func (d *TagDAO) Count(ctx context.Context) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNilDB
	}
	ctx = withContext(ctx)

	var total int64
	if err := d.db.WithContext(ctx).Model(&Tag{}).Count(&total).Error; err != nil {
		return 0, fmt.Errorf("dao: count tags failed: %w", err)
	}
	return total, nil
}

// CountPosts 统计每个标签关联的文章数量，关联表不存在时返回空结果
func (d *TagDAO) CountPosts(ctx context.Context, tagIDs []int64) (map[int64]int64, error) {
	result := make(map[int64]int64)
	if d == nil || d.db == nil {
		return result, ErrNilDB
	}

	ids := normalizeIDs(tagIDs)
	if len(ids) == 0 {
		return result, nil
	}
	ctx = withContext(ctx)

	type countRow struct {
		TagID int64 `gorm:"column:tag_id"`
		Cnt   int64 `gorm:"column:cnt"`
	}

	sql := fmt.Sprintf(
		"SELECT tag_id, COUNT(*) AS cnt FROM %s WHERE tag_id IN (%s) GROUP BY tag_id",
		TableArticleTag,
		placeholders(len(ids)),
	)

	args := make([]interface{}, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
	}

	rows := make([]countRow, 0, len(ids))
	if err := d.db.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error; err != nil {
		// 关联表尚未创建时不阻断主流程，仅返回空统计
		return result, nil
	}

	for _, r := range rows {
		result[r.TagID] = r.Cnt
	}
	return result, nil
}

// WithPostCount 为标签列表填充文章数量
func (d *TagDAO) WithPostCount(ctx context.Context, tags []Tag) ([]Tag, error) {
	if len(tags) == 0 {
		return tags, nil
	}

	ids := make([]int64, 0, len(tags))
	for _, t := range tags {
		ids = append(ids, t.ID)
	}

	counts, err := d.CountPosts(ctx, ids)
	if err != nil {
		return tags, err
	}

	for i := range tags {
		tags[i].PostCount = counts[tags[i].ID]
	}
	return tags, nil
}

// -----------------------------------------------------------------------------
// 写入
// -----------------------------------------------------------------------------

// Create 新建标签，slug 为空时自动生成，冲突时自动追加后缀
func (d *TagDAO) Create(ctx context.Context, in *Tag) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	if in == nil {
		return nil, fmt.Errorf("%w: tag payload is nil", ErrInvalidTag)
	}
	ctx = withContext(ctx)

	tag := Tag{
		Name:  strings.TrimSpace(in.Name),
		Slug:  strings.TrimSpace(in.Slug),
		Color: strings.TrimSpace(in.Color),
		Sort:  in.Sort,
	}

	if tag.Slug == "" {
		tag.Slug = SlugifyTag(tag.Name)
	}
	if err := tag.Validate(); err != nil {
		return nil, err
	}

	nameExists, err := d.nameExists(ctx, tag.Name, 0)
	if err != nil {
		return nil, err
	}
	if nameExists {
		return nil, fmt.Errorf("%w: name %q", ErrTagDuplicated, tag.Name)
	}

	slug, err := d.ensureUniqueSlug(ctx, tag.Slug, 0)
	if err != nil {
		return nil, err
	}
	tag.Slug = slug

	if err := d.db.WithContext(ctx).Create(&tag).Error; err != nil {
		if isDuplicateKeyError(err) {
			return nil, ErrTagDuplicated
		}
		return nil, fmt.Errorf("dao: create tag failed: %w", err)
	}

	return &tag, nil
}

// Update 更新标签，仅覆盖入参中非空字段
func (d *TagDAO) Update(ctx context.Context, id int64, in *Tag) (*Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	if id <= 0 || in == nil {
		return nil, fmt.Errorf("%w: invalid update payload", ErrInvalidTag)
	}
	ctx = withContext(ctx)

	existing, err := d.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	updated := *existing
	if name := strings.TrimSpace(in.Name); name != "" {
		updated.Name = name
	}
	if slug := strings.TrimSpace(in.Slug); slug != "" {
		updated.Slug = slug
	}
	if color := strings.TrimSpace(in.Color); color != "" {
		updated.Color = color
	}
	updated.Sort = in.Sort

	if updated.Slug == "" {
		updated.Slug = SlugifyTag(updated.Name)
	}
	if err := updated.Validate(); err != nil {
		return nil, err
	}

	nameExists, err := d.nameExists(ctx, updated.Name, id)
	if err != nil {
		return nil, err
	}
	if nameExists {
		return nil, fmt.Errorf("%w: name %q", ErrTagDuplicated, updated.Name)
	}

	slug, err := d.ensureUniqueSlug(ctx, updated.Slug, id)
	if err != nil {
		return nil, err
	}
	updated.Slug = slug

	updated.ID = id
	if err := d.db.WithContext(ctx).
		Model(&Tag{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"name":  updated.Name,
			"slug":  updated.Slug,
			"color": updated.Color,
			"sort":  updated.Sort,
		}).Error; err != nil {
		if isDuplicateKeyError(err) {
			return nil, ErrTagDuplicated
		}
		return nil, fmt.Errorf("dao: update tag failed: %w", err)
	}

	return d.GetByID(ctx, id)
}

// FindOrCreateByName 按名称查找标签，不存在则创建
func (d *TagDAO) FindOrCreateByName(ctx context.Context, name string) (*Tag, error) {
	tag, err := d.GetByName(ctx, name)
	if err == nil {
		return tag, nil
	}
	if !errors.Is(err, ErrTagNotFound) {
		return nil, err
	}
	return d.Create(ctx, &Tag{Name: name})
}

// ResolveNames 批量解析标签名称，返回去重后的标签集合
func (d *TagDAO) ResolveNames(ctx context.Context, names []string) ([]Tag, error) {
	if d == nil || d.db == nil {
		return nil, ErrNilDB
	}
	ctx = withContext(ctx)

	seen := make(map[string]struct{})
	unique := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		unique = append(unique, name)
	}

	result := make([]Tag, 0, len(unique))
	for _, name := range unique {
		tag, err := d.FindOrCreateByName(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("dao: resolve tag %q failed: %w", name, err)
		}
		result = append(result, *tag)
	}
	return result, nil
}

// Delete 删除标签（软删除）
func (d *TagDAO) Delete(ctx context.Context, id int64) error {
	if d == nil || d.db == nil {
		return ErrNilDB
	}
	if id <= 0 {
		return fmt.Errorf("%w: invalid id %d", ErrInvalidTag, id)
	}
	ctx = withContext(ctx)

	if _, err := d.GetByID(ctx, id); err != nil {
		return err
	}

	if err := d.db.WithContext(ctx).Delete(&Tag{}, id).Error; err != nil {
		return fmt.Errorf("dao: delete tag failed: %w", err)
	}
	return nil
}

// BatchDelete 批量删除标签，返回实际删除条数
func (d *TagDAO) BatchDelete(ctx context.Context, ids []int64) (int64, error) {
	if d == nil || d.db == nil {
		return 0, ErrNilDB
	}
	ctx = withContext(ctx)

	ids = normalizeIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}

	res := d.db.WithContext(ctx).Where("id IN ?", ids).Delete(&Tag{})
	if res.Error != nil {
		return 0, fmt.Errorf("dao: batch delete tags failed: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// -----------------------------------------------------------------------------
// 内部工具
// -----------------------------------------------------------------------------

// SlugifyTag 将标签名称转换为 URL 友好的 slug
func SlugifyTag(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return "tag"
	}
	s = tagNonSlugRe.ReplaceAllString(s, "-")
	s = tagMultiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "tag"
	}
	return truncateRunes(s, TagSlugMaxLen)
}

func (d *TagDAO) nameExists(ctx context.Context, name string, excludeID int64) (bool, error) {
	if d == nil || d.db == nil {
		return false, ErrNilDB
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false, nil
	}

	tx := d.db.WithContext(ctx).Model(&Tag{}).Unscoped().Where("name = ?", name)
	if excludeID > 0 {
		tx = tx.Where("id <> ?", excludeID)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return false, fmt.Errorf("dao: check tag name failed: %w", err)
	}
	return total > 0, nil
}

func (d *TagDAO) slugExists(ctx context.Context, slug string, excludeID int64) (bool, error) {
	if d == nil || d.db == nil {
		return false, ErrNilDB
	}
	if strings.TrimSpace(slug) == "" {
		return false, nil
	}

	tx := d.db.WithContext(ctx).Model(&Tag{}).Unscoped().Where("slug = ?", slug)
	if excludeID > 0 {
		tx = tx.Where("id <> ?", excludeID)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return false, fmt.Errorf("dao: check tag slug failed: %w", err)
	}
	return total > 0, nil
}

func (d *TagDAO) ensureUniqueSlug(ctx context.Context, base string, excludeID int64) (string, error) {
	slug := strings.TrimSpace(base)
	if slug == "" {
		slug = "tag"
	}
	slug = truncateRunes(slug, TagSlugMaxLen)

	exists, err := d.slugExists(ctx, slug, excludeID)
	if err != nil {
		return "", err
	}
	if !exists {
		return slug, nil
	}

	for i := 2; i <= slugSuffixMaxRetry; i++ {
		candidate := truncateRunes(fmt.Sprintf("%s-%d", slug, i), TagSlugMaxLen)
		exists, err := d.slugExists(ctx, candidate, excludeID)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", ErrTagDuplicated
}

func safeOrderClause(order string) string {
	switch strings.ToLower(strings.TrimSpace(order)) {
	case "name", "name asc":
		return "name asc"
	case "name desc":
		return "name desc"
	case "created_at", "created_at asc":
		return "created_at asc"
	case "created_at desc":
		return "created_at desc"
	case "id asc":
		return "id asc"
	case "id desc":
		return "id desc"
	case "sort asc":
		return "sort asc, id asc"
	case "sort desc":
		return "sort desc, id desc"
	default:
		return "id desc"
	}
}

func normalizeIDs(ids []int64) []int64 {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(ids))
	result := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if max <= 0 || len(r) <= max {
		return s
	}
	return string(r[:max])
}

func escapeLikeKeyword(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 4)
	for _, r := range s {
		switch r {
		case '\\\', '%', '_':
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint failed") ||
		strings.Contains(msg, "duplicate entry") ||
		strings.Contains(msg, "duplicate key value")
}

func withContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
