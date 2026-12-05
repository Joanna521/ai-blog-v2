package dao

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// Tag 博客标签实体
type Tag struct {
	ID           uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	Name         string    `gorm:"size:64;uniqueIndex;not null" json:"name"`
	Slug         string    `gorm:"size:80;uniqueIndex;not null" json:"slug"`
	Description  string    `gorm:"size:255" json:"description"`
	Color        string    `gorm:"size:16" json:"color"`
	ArticleCount int64     `gorm:"-"` json:"article_count"
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// TableName 指定表名
func (Tag) TableName() string {
	return "tags"
}

// ArticleTag 文章与标签的多对多关联表
type ArticleTag struct {
	ID        uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	ArticleID uint64    `gorm:"index:idx_article_tag,unique;not null" json:"article_id"`
	TagID     uint64    `gorm:"index:idx_article_tag,unique;not null" json:"tag_id"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 指定表名
func (ArticleTag) TableName() string {
	return "article_tags"
}

var (
	// ErrTagNotFound 标签不存在
	ErrTagNotFound = errors.New("tag not found")
	// ErrTagExists 标签名称已存在
	ErrTagExists = errors.New("tag already exists")
	// ErrTagEmptyName 标签名称为空
	ErrTagEmptyName = errors.New("tag name is empty")
)

// tagDB 标签模块使用的 gorm 实例
var tagDB *gorm.DB

// InitTagDB 注入 gorm 数据库实例（由 main 或 db 初始化模块调用）
func InitTagDB(db *gorm.DB) {
	tagDB = db
}

// TagDB 返回当前 dao 层使用的 gorm 实例
func TagDB() *gorm.DB {
	return tagDB
}

// AutoMigrateTag 自动迁移标签相关表结构
func AutoMigrateTag() error {
	db, err := ensureTagDB()
	if err != nil {
		return err
	}
	return db.AutoMigrate(&Tag{}, &ArticleTag{})
}

// ensureTagDB 校验数据库是否已初始化
func ensureTagDB() (*gorm.DB, error) {
	if tagDB == nil {
		return nil, errors.New("dao: tag database not initialized, please call InitTagDB first")
	}
	return tagDB, nil
}

// SlugifyTagName 将标签名转换为 URL 友好的 slug
func SlugifyTagName(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteRune('-')
			lastDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "tag"
	}
	return slug
}

// uniqueTagSlug 生成唯一的 slug，excludeID 用于更新时排除自身
func uniqueTagSlug(db *gorm.DB, name string, excludeID uint64) (string, error) {
	base := SlugifyTagName(name)
	slug := base
	for i := 1; ; i++ {
		var count int64
		q := db.Model(&Tag{}).Where("slug = ?", slug)
		if excludeID > 0 {
			q = q.Where("id <> ?", excludeID)
		}
		if err := q.Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
}

// CreateTag 新增标签
func CreateTag(tag *Tag) error {
	db, err := ensureTagDB()
	if err != nil {
		return err
	}
	if strings.TrimSpace(tag.Name) == "" {
		return ErrTagEmptyName
	}
	tag.Name = strings.TrimSpace(tag.Name)

	var count int64
	if err := db.Model(&Tag{}).Where("name = ?", tag.Name).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrTagExists
	}

	if tag.Slug == "" {
		slug, err := uniqueTagSlug(db, tag.Name, 0)
		if err != nil {
			return err
		}
		tag.Slug = slug
	}

	now := time.Now()
	tag.CreatedAt = now
	tag.UpdatedAt = now
	return db.Create(tag).Error
}

// UpdateTag 更新标签
func UpdateTag(tag *Tag) error {
	db, err := ensureTagDB()
	if err != nil {
		return err
	}
	if tag.ID == 0 {
		return ErrTagNotFound
	}
	if strings.TrimSpace(tag.Name) == "" {
		return ErrTagEmptyName
	}
	tag.Name = strings.TrimSpace(tag.Name)

	var count int64
	if err := db.Model(&Tag{}).Where("name = ? AND id <> ?", tag.Name, tag.ID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrTagExists
	}

	slug := tag.Slug
	if slug == "" {
		slug, err = uniqueTagSlug(db, tag.Name, tag.ID)
		if err != nil {
			return err
		}
	}

	tag.Slug = slug
	tag.UpdatedAt = time.Now()

	res := db.Model(&Tag{}).Where("id = ?", tag.ID).Updates(map[string]interface{}{
		"name":        tag.Name,
		"slug":        tag.Slug,
		"description": tag.Description,
		"color":       tag.Color,
		"updated_at":  tag.UpdatedAt,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrTagNotFound
	}
	return nil
}

// DeleteTag 删除标签，同时清理文章关联关系
func DeleteTag(id uint64) error {
	db, err := ensureTagDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Tag{}).Where("id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrTagNotFound
		}
		if err := tx.Where("tag_id = ?", id).Delete(&ArticleTag{}).Error; err != nil {
			return err
		}
		return tx.Delete(&Tag{}, id).Error
	})
}

// GetTagByID 按 ID 查询标签
func GetTagByID(id uint64) (*Tag, error) {
	db, err := ensureTagDB()
	if err != nil {
		return nil, err
	}
	var tag Tag
	if err := db.First(&tag, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTagNotFound
		}
		return nil, err
	}
	return &tag, nil
}

// GetTagBySlug 按 slug 查询标签
func GetTagBySlug(slug string) (*Tag, error) {
	db, err := ensureTagDB()
	if err != nil {
		return nil, err
	}
	var tag Tag
	if err := db.Where("slug = ?", slug).First(&tag).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrTagNotFound
		}
		return nil, err
	}
	return &tag, nil
}

// ListTags 分页查询标签，keyword 为空时返回全部
func ListTags(keyword string, page, pageSize int) ([]Tag, int64, error) {
	db, err := ensureTagDB()
	if err != nil {
		return nil, 0, err
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	buildQuery := func() *gorm.DB {
		q := db.Model(&Tag{})
		if kw := strings.TrimSpace(keyword); kw != "" {
			like := "%" + kw + "%"
			q = q.Where("name LIKE ? OR slug LIKE ?", like, like)
		}
		return q
	}

	var total int64
	if err := buildQuery().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var tags []Tag
	if err := buildQuery().
		Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&tags).Error; err != nil {
		return nil, 0, err
	}

	if err := attachTagArticleCount(db, tags); err != nil {
		return nil, 0, err
	}
	return tags, total, nil
}

// CountTags 统计标签总数
func CountTags() (int64, error) {
	db, err := ensureTagDB()
	if err != nil {
		return 0, err
	}
	var total int64
	if err := db.Model(&Tag{}).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// FindOrCreateTags 按名称批量查找标签，不存在则自动创建（用于文章保存时解析标签）
func FindOrCreateTags(names []string) ([]Tag, error) {
	db, err := ensureTagDB()
	if err != nil {
		return nil, err
	}

	result := make([]Tag, 0, len(names))
	seen := make(map[string]bool, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true

		var tag Tag
		err := db.Where("name = ?", name).First(&tag).Error
		if err == nil {
			result = append(result, tag)
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}

		slug, err := uniqueTagSlug(db, name, 0)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		tag = Tag{Name: name, Slug: slug, CreatedAt: now, UpdatedAt: now}
		if err := db.Create(&tag).Error; err != nil {
			return nil, err
		}
		result = append(result, tag)
	}
	return result, nil
}

// ListTagsByArticleID 查询指定文章的标签列表
func ListTagsByArticleID(articleID uint64) ([]Tag, error) {
	db, err := ensureTagDB()
	if err != nil {
		return nil, err
	}
	var tags []Tag
	if err := db.Table("tags").
		Select("tags.*").
		Joins("JOIN article_tags ON article_tags.tag_id = tags.id").
		Where("article_tags.article_id = ?", articleID).
		Order("tags.id ASC").
		Scan(&tags).Error; err != nil {
		return nil, err
	}
	if err := attachTagArticleCount(db, tags); err != nil {
		return nil, err
	}
	return tags, nil
}

// SyncArticleTags 重建文章与标签的关联关系
func SyncArticleTags(articleID uint64, tagIDs []uint64) error {
	db, err := ensureTagDB()
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("article_id = ?", articleID).Delete(&ArticleTag{}).Error; err != nil {
			return err
		}
		if len(tagIDs) == 0 {
			return nil
		}
		relations := make([]ArticleTag, 0, len(tagIDs))
		now := time.Now()
		for _, id := range tagIDs {
			if id == 0 {
				continue
			}
			relations = append(relations, ArticleTag{ArticleID: articleID, TagID: id, CreatedAt: now})
		}
		if len(relations) == 0 {
			return nil
		}
		return tx.CreateInBatches(relations, 100).Error
	})
}

// attachTagArticleCount 批量填充标签下的文章数量
func attachTagArticleCount(db *gorm.DB, tags []Tag) error {
	if len(tags) == 0 {
		return nil
	}
	ids := make([]uint64, 0, len(tags))
	for i := range tags {
		ids = append(ids, tags[i].ID)
	}

	type countRow struct {
		TagID uint64 `gorm:"column:tag_id"`
		Total int64  `gorm:"column:total"`
	}
	var rows []countRow
	if err := db.Table("article_tags").
		Select("tag_id, COUNT(*) AS total").
		Where("tag_id IN ?", ids).
		Group("tag_id").
		Scan(&rows).Error; err != nil {
		return err
	}

	countMap := make(map[uint64]int64, len(rows))
	for _, r := range rows {
		countMap[r.TagID] = r.Total
	}
	for i := range tags {
		tags[i].ArticleCount = countMap[tags[i].ID]
	}
	return nil
}
