package model

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Comment 表示一篇博客文章下的评论（支持一级回复）。
type Comment struct {
	// ID 主键
	ID uint `gorm:"primaryKey" json:"id"`

	// ArticleID 所属文章 ID
	ArticleID uint `gorm:"column:article_id;index;not null" json:"articleId"`

	// UserID 评论作者用户 ID（0 表示游客评论）
	UserID uint `gorm:"column:user_id;index;not null" json:"userId"`

	// ParentID 直接父评论 ID，0 表示顶级评论
	ParentID uint `gorm:"column:parent_id;index;default:0" json:"parentId"`

	// RootID 顶级评论 ID，便于按楼聚合查询，0 表示自身即顶级
	RootID uint `gorm:"column:root_id;index;default:0" json:"rootId"`

	// ReplyToName 被回复者昵称（冗余字段，前端展示 "回复 xxx" 用）
	ReplyToName string `gorm:"column:reply_to_name;type:varchar(64)" json:"replyToName"`

	// AuthorName 冗余的作者昵称，避免列表查询联表
	AuthorName string `gorm:"column:author_name;type:varchar(64)" json:"authorName"`

	// AuthorAvatar 冗余的作者头像地址
	AuthorAvatar string `gorm:"column:author_avatar;type:varchar(255)" json:"authorAvatar"`

	// Content 评论正文（纯文本或轻量 Markdown）
	Content string `gorm:"type:text;not null" json:"content"`

	// IP 评论者 IP，用于风控与展示归属地
	IP string `gorm:"type:varchar(64)" json:"-"`

	// Status 状态：pending 待审核 / published 已发布 / deleted 已删除 / spam 垃圾
	Status string `gorm:"type:varchar(16);default:'published'" json:"status"`

	// LikeCount 点赞数
	LikeCount int `gorm:"column:like_count;default:0" json:"likeCount"`

	// CreatedAt 创建时间
	CreatedAt time.Time `gorm:"column:created_at" json:"createdAt"`

	// UpdatedAt 更新时间
	UpdatedAt time.Time `gorm:"column:updated_at" json:"updatedAt"`

	// DeletedAt 软删除时间
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

// TableName 指定表名。
func (Comment) TableName() string {
	return "comments"
}

const (
	// CommentStatusPending 待审核
	CommentStatusPending = "pending"
	// CommentStatusPublished 已发布
	CommentStatusPublished = "published"
	// CommentStatusDeleted 已删除
	CommentStatusDeleted = "deleted"
	// CommentStatusSpam 垃圾评论
	CommentStatusSpam = "spam"
)

// 评论长度限制
const (
	CommentMinLen = 1
	CommentMaxLen = 2000
)

// ErrCommentContentEmpty 评论内容为空
var ErrCommentContentEmpty = errors.New("评论内容不能为空")

// ErrCommentContentTooLong 评论过长
var ErrCommentContentTooLong = errors.New("评论内容过长")

// ErrCommentArticleInvalid 文章 ID 非法
var ErrCommentArticleInvalid = errors.New("文章 ID 非法")

// Normalize 清洗并校验评论字段，同时补全 RootID。
// 规则：去除首尾空白；ParentID 为 0 时 RootID 也为 0。
func (c *Comment) Normalize() error {
	c.Content = strings.TrimSpace(c.Content)
	c.AuthorName = strings.TrimSpace(c.AuthorName)
	c.ReplyToName = strings.TrimSpace(c.ReplyToName)

	if c.ArticleID == 0 {
		return ErrCommentArticleInvalid
	}
	if len(c.Content) < CommentMinLen {
		return ErrCommentContentEmpty
	}
	if len([]rune(c.Content)) > CommentMaxLen {
		return ErrCommentContentTooLong
	}
	if c.ParentID == 0 {
		c.RootID = 0
	} else if c.RootID == 0 {
		// 顶级评论时 RootID 即自身 ParentID
		c.RootID = c.ParentID
	}
	if c.Status == "" {
		c.Status = CommentStatusPublished
	}
	return nil
}

// IsReply 是否为回复（非顶级评论）。
func (c *Comment) IsReply() bool {
	return c.ParentID != 0
}

// CommentTreeNode 评论树节点，用于返回给前端的嵌套结构。
type CommentTreeNode struct {
	Comment
	Children []CommentTreeNode `json:"children"`
}

// CommentCreateInput 创建评论的请求参数。
type CommentCreateInput struct {
	ArticleID   uint   `json:"articleId"`
	ParentID    uint   `json:"parentId"`
	Content     string `json:"content"`
	ReplyToName string `json:"replyToName"`
}

// CommentListQuery 评论列表查询条件。
type CommentListQuery struct {
	ArticleID uint   `form:"articleId"`
	UserID    uint   `form:"userId"`
	Status    string `form:"status"`
	Keyword   string `form:"keyword"`
	Page      int    `form:"page"`
	PageSize  int    `form:"pageSize"`
}

// Offset 计算分页偏移量。
func (q *CommentListQuery) Offset() int {
	if q.Page <= 0 {
		q.Page = 1
	}
	return (q.Page - 1) * q.Limit()
}

// Limit 计算每页条数，默认 20，最大 100。
func (q *CommentListQuery) Limit() int {
	if q.PageSize <= 0 {
		return 20
	}
	if q.PageSize > 100 {
		return 100
	}
	return q.PageSize
}
