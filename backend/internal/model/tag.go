package model

import (
	"strings"
	"time"
	"unicode"

	"gorm.io/gorm"
)

// Tag 文章标签模型。
// 一个标签可以被多篇文章使用（多对多通过 TagArticle 关联表实现）。
type Tag struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Name      string         `gorm:"size:50;not null;uniqueIndex:idx_tags_name" json:"name"`
	Slug      string         `gorm:"size:80;not null;uniqueIndex:idx_tags_slug" json:"slug"`
	Color     string         `gorm:"size:20" json:"color"`
	Sort      int            `gorm:"not null;default:0" json:"sort"`
	ArticleCount int         `gorm:"-" json:"article_count"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TagArticle 标签与文章的关联表（多对多）。
// 单独定义结构体，避免在 Article 模型尚未生成时产生循环依赖。
type TagArticle struct {
	TagID     uint      `gorm:"primaryKey;index:idx_tag_article,priority:1" json:"tag_id"`
	ArticleID uint      `gorm:"primaryKey;index:idx_tag_article,priority:2" json:"article_id"`
	CreatedAt time.Time `json:"created_at"`
}

// TableName 指定 tags 表名。
func (Tag) TableName() string {
	return "tags"
}

// TableName 指定 tag_articles 表名。
func (TagArticle) TableName() string {
	return "tag_articles"
}

// BeforeCreate 在创建前自动补全 Slug 与默认颜色。
func (t *Tag) BeforeCreate(tx *gorm.DB) error {
	if strings.TrimSpace(t.Name) == "" {
		return gorm.ErrInvalidField
	}
	t.Name = strings.TrimSpace(t.Name)
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	if t.Color == "" {
		t.Color = "#4F8EF7"
	}
	return nil
}

// BeforeUpdate 在更新前同步 Slug。
func (t *Tag) BeforeUpdate(tx *gorm.DB) error {
	if strings.TrimSpace(t.Name) != "" {
		t.Name = strings.TrimSpace(t.Name)
	}
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	return nil
}

// Slugify 将任意名称转换为 URL 友好的 slug。
// 中文等非 ASCII 字符会被保留（URL 编码后使用），空格与非法字符转为连字符。
func Slugify(name string) string {
	var b strings.Builder
	lastDash := false

	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}

	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "tag"
	}
	if len(slug) > 80 {
		slug = slug[:80]
	}
	return slug
}
