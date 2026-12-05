package model

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
)

const (
	// TableNameTags 是标签主表表名。
	TableNameTags = "tags"
	// TableNameArticleTags 是文章与标签的关联表表名。
	TableNameArticleTags = "article_tags"

	// MaxTagNameLength 标签名称最大字符数。
	MaxTagNameLength = 50
	// MaxTagSlugLength 标签 slug 最大字节数。
	MaxTagSlugLength = 60
	// MaxTagDescriptionLength 标签描述最大字符数。
	MaxTagDescriptionLength = 200
	// MaxTagColorLength 标签颜色最大长度（#RRGGBB）。
	MaxTagColorLength = 7

	// DefaultTagColor 标签默认展示颜色。
	DefaultTagColor = "#5B8FF9"

	// 标签列表分页默认值与上限。
	defaultTagPageSize = 20
	maxTagPageSize     = 100
)

var (
	ErrTagNameEmpty    = errors.New("model: tag name is required")
	ErrTagNameTooLong  = errors.New("model: tag name is too long")
	ErrTagSlugEmpty    = errors.New("model: tag slug is required")
	ErrTagSlugTooLong  = errors.New("model: tag slug is too long")
	ErrTagDescTooLong  = errors.New("model: tag description is too long")
	ErrTagColorInvalid = errors.New("model: tag color must be a hex value like #RRGGBB")
)

// Tag 博客标签模型，对应 tags 表。
type Tag struct {
	ID           uint64         `json:"id" gorm:"column:id;primaryKey;autoIncrement"`
	Name         string         `json:"name" gorm:"column:name;type:varchar(50);not null;uniqueIndex:idx_tags_name"`
	Slug         string         `json:"slug" gorm:"column:slug;type:varchar(60);not null;uniqueIndex:idx_tags_slug"`
	Description  string         `json:"description" gorm:"column:description;type:varchar(200);not null;default:''"`
	Color        string         `json:"color" gorm:"column:color;type:varchar(7);not null;default:'#5B8FF9'"`
	ArticleCount int64          `json:"article_count" gorm:"column:article_count;not null;default:0"`
	SortOrder    int            `json:"sort_order" gorm:"column:sort_order;not null;default:0"`
	CreatedAt    time.Time      `json:"created_at" gorm:"column:created_at;index"`
	UpdatedAt    time.Time      `json:"updated_at" gorm:"column:updated_at"`
	DeletedAt    gorm.DeletedAt `json:"-" gorm:"column:deleted_at;index"`
}

// TableName 显式声明表名，避免 GORM 复数化推断。
func (Tag) TableName() string {
	return TableNameTags
}

// BeforeCreate 在插入前补齐默认字段并做校验。
func (t *Tag) BeforeCreate(_ *gorm.DB) error {
	return t.FillDefaults()
}

// BeforeUpdate 在更新前刷新时间戳并做校验。
func (t *Tag) BeforeUpdate(_ *gorm.DB) error {
	t.UpdatedAt = time.Now()
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	return t.Validate()
}

// FillDefaults 补齐创建标签时的默认字段，供 service 层写库前调用。
func (t *Tag) FillDefaults() error {
	if strings.TrimSpace(t.Color) == "" {
		t.Color = DefaultTagColor
	} else {
		t.Color = NormalizeColor(t.Color)
	}
	if strings.TrimSpace(t.Slug) == "" {
		t.Slug = Slugify(t.Name)
	}
	if t.ArticleCount < 0 {
		t.ArticleCount = 0
	}
	now := time.Now()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	t.UpdatedAt = now
	return t.Validate()
}

// Validate 校验标签字段合法性，同时会就地清理首尾空白。
func (t *Tag) Validate() error {
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		return ErrTagNameEmpty
	}
	if utf8.RuneCountInString(t.Name) > MaxTagNameLength {
		return ErrTagNameTooLong
	}

	t.Slug = strings.TrimSpace(t.Slug)
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	if t.Slug == "" {
		return ErrTagSlugEmpty
	}
	if len(t.Slug) > MaxTagSlugLength {
		return ErrTagSlugTooLong
	}

	if utf8.RuneCountInString(t.Description) > MaxTagDescriptionLength {
		return ErrTagDescTooLong
	}
	if !isValidHexColor(t.Color) {
		return ErrTagColorInvalid
	}
	return nil
}

// ArticleTag 文章与标签的多对多关联记录，对应 article_tags 表。
type ArticleTag struct {
	ArticleID uint64    `json:"article_id" gorm:"column:article_id;primaryKey"`
	TagID     uint64    `json:"tag_id" gorm:"column:tag_id;primaryKey"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`
}

// TableName 显式声明关联表表名。
func (ArticleTag) TableName() string {
	return TableNameArticleTags
}

// BeforeCreate 关联记录写入前补齐创建时间。
func (a *ArticleTag) BeforeCreate(_ *gorm.DB) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now()
	}
	return nil
}

// TagQuery 标签列表查询参数。
type TagQuery struct {
	Keyword  string `json:"keyword"`
	OrderBy  string `json:"order_by"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

// Normalize 规整分页与排序参数，非法值回退到默认值。
func (q *TagQuery) Normalize() {
	q.Keyword = strings.TrimSpace(q.Keyword)
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = defaultTagPageSize
	}
	if q.PageSize > maxTagPageSize {
		q.PageSize = maxTagPageSize
	}
	switch strings.ToLower(strings.TrimSpace(q.OrderBy)) {
	case "id", "name", "slug", "article_count", "created_at", "updated_at":
		q.OrderBy = strings.ToLower(strings.TrimSpace(q.OrderBy))
	default:
		q.OrderBy = "article_count"
	}
}

// Offset 返回分页偏移量。
func (q TagQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}

// Limit 返回分页大小。
func (q TagQuery) Limit() int {
	return q.PageSize
}

// Slugify 将标签名称转换为 URL 友好的 slug。
// 纯 ASCII 名称按常规规则转换；中文等非 ASCII 名称使用稳定短哈希兜底，保证唯一可寻址。
func Slugify(raw string) string {
	src := strings.ToLower(strings.TrimSpace(raw))

	var builder strings.Builder
	builder.Grow(len(src))
	lastDash := true
	for _, r := range src {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if !lastDash && builder.Len() > 0 {
				builder.WriteRune('-')
				lastDash = true
			}
		default:
			// 非 ASCII 字符（例如中文）不进入 slug，交给兜底逻辑。
		}
	}

	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		slug = "tag-" + ShortHash(raw)
	}
	if len(slug) > MaxTagSlugLength {
		slug = strings.Trim(slug[:MaxTagSlugLength], "-")
	}
	if slug == "" {
		slug = "tag"
	}
	return slug
}

// UniqueSlug 基于名称生成 slug，并在冲突时自动追加数字后缀。
// exists 用于查询 slug 是否已被占用，可为 nil（表示不做冲突检查）。
func UniqueSlug(name string, exists func(slug string) bool) string {
	base := Slugify(name)
	if exists == nil {
		return base
	}
	if !exists(base) {
		return base
	}

	for i := 2; i < 1000; i++ {
		suffix := "-" + strconv.FormatUint(uint64(i), 10)
		candidate := base
		if len(candidate)+len(suffix) > MaxTagSlugLength {
			candidate = strings.TrimRight(candidate[:MaxTagSlugLength-len(suffix)], "-")
		}
		candidate += suffix
		if !exists(candidate) {
			return candidate
		}
	}

	fallback := ShortHash(name)
	if len(base)+1+len(fallback) <= MaxTagSlugLength {
		fallback = base + "-" + fallback
	}
	return strings.Trim(fallback, "-")
}

// ShortHash 返回名称的稳定短哈希（FNV-1a 十六进制），用于兜底 slug。
func ShortHash(raw string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(strings.TrimSpace(raw))))
	return strconv.FormatUint(uint64(h.Sum32()), 16)
}

// NormalizeColor 将颜色规整为大写十六进制，非法值回退为默认颜色。
func NormalizeColor(color string) string {
	c := strings.ToUpper(strings.TrimSpace(color))
	if !isValidHexColor(c) {
		return DefaultTagColor
	}
	return c
}

// isValidHexColor 判断颜色是否为 #RGB / #RRGGBB 形式的合法十六进制值，空值视为合法。
func isValidHexColor(color string) bool {
	if color == "" {
		return true
	}
	if len(color) != MaxTagColorLength || color[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(color[1:], 16, 32)
	return err == nil
}

// String 便于日志输出的简短描述。
func (t Tag) String() string {
	return fmt.Sprintf("Tag{id=%d name=%q slug=%q articles=%d}", t.ID, t.Name, t.Slug, t.ArticleCount)
}
