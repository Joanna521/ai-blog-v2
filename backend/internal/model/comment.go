package model

import (
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

// 评论状态常量
const (
	// CommentStatusPending 待审核
	CommentStatusPending = "pending"
	// CommentStatusApproved 已通过（默认）
	CommentStatusApproved = "approved"
	// CommentStatusSpam 垃圾评论
	CommentStatusSpam = "spam"
)

const (
	// CommentMaxContentLength 单条评论允许的最大字符数
	CommentMaxContentLength = 2000
	// CommentMaxDepth 允许的最大回复层级
	CommentMaxDepth = 3
	// CommentDefaultPageSize 评论列表默认分页大小
	CommentDefaultPageSize = 20
	// CommentMaxPageSize 评论列表最大分页大小
	CommentMaxPageSize = 100
)

var (
	ErrCommentContentEmpty   = errors.New("评论内容不能为空")
	ErrCommentContentTooLong = errors.New("评论内容超出长度限制")
	ErrCommentPostRequired   = errors.New("评论必须关联一篇文章")
	ErrCommentInvalidStatus  = errors.New("非法的评论状态")
	ErrCommentDepthExceeded  = errors.New("评论层级过深")
	ErrCommentNotFound       = errors.New("评论不存在")
)

// Comment 文章评论模型。
// 通过 ParentID 支持一级嵌套回复，RootID 冗余存储顶级评论 ID 便于按楼层聚合。
type Comment struct {
	ID          uint           `gorm:"primaryKey;autoIncrement" json:"id"`
	PostID      uint           `gorm:"column:post_id;index;not null" json:"post_id"`
	Post        Post           `gorm:"foreignKey:PostID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	UserID      uint           `gorm:"column:user_id;index;not null" json:"user_id"`
	User        User           `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"user,omitempty"`
	ParentID    uint           `gorm:"column:parent_id;index" json:"parent_id"`
	RootID      uint           `gorm:"column:root_id;index" json:"root_id"`
	ReplyToID   uint           `gorm:"column:reply_to_id" json:"reply_to_id"`
	ReplyToName string         `gorm:"column:reply_to_name;size:64" json:"reply_to_name,omitempty"`
	Content     string         `gorm:"column:content;type:text;not null" json:"content"`
	IP          string         `gorm:"column:ip;size:64" json:"ip,omitempty"`
	UserAgent   string         `gorm:"column:user_agent;size:255" json:"-"`
	LikeCount   int            `gorm:"column:like_count;not null;default:0" json:"like_count"`
	Status      string         `gorm:"column:status;size:16;not null;default:approved;index" json:"status"`
	CreatedAt   time.Time      `gorm:"column:created_at;index" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

// TableName 指定 GORM 表名
func (Comment) TableName() string {
	return "comments"
}

// BeforeCreate 入库前钩子：补默认值并做合法性校验
func (c *Comment) BeforeCreate(_ *gorm.DB) error {
	c.Normalize()
	if c.Status == "" {
		c.Status = CommentStatusApproved
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	c.UpdatedAt = c.CreatedAt
	return nil
}

// BeforeUpdate 更新前钩子
func (c *Comment) BeforeUpdate(_ *gorm.DB) error {
	c.Normalize()
	if err := c.Validate(); err != nil {
		return err
	}
	c.UpdatedAt = time.Now()
	return nil
}

// Normalize 清理内容首尾空白，并统一状态大小写
func (c *Comment) Normalize() {
	c.Content = strings.TrimSpace(c.Content)
	c.Status = strings.TrimSpace(strings.ToLower(c.Status))
	c.ReplyToName = strings.TrimSpace(c.ReplyToName)
	if c.ParentID == 0 {
		c.RootID = 0
	}
}

// Validate 校验评论字段合法性
func (c *Comment) Validate() error {
	if strings.TrimSpace(c.Content) == "" {
		return ErrCommentContentEmpty
	}
	if len([]rune(c.Content)) > CommentMaxContentLength {
		return ErrCommentContentTooLong
	}
	if c.PostID == 0 {
		return ErrCommentPostRequired
	}
	switch c.Status {
	case "", CommentStatusPending, CommentStatusApproved, CommentStatusSpam:
	default:
		return ErrCommentInvalidStatus
	}
	return nil
}

// IsApproved 是否为已通过审核的评论
func (c *Comment) IsApproved() bool {
	return c.Status == CommentStatusApproved
}

// IsReply 是否为回复（有父评论）
func (c *Comment) IsReply() bool {
	return c.ParentID > 0
}

// Depth 计算评论层级，顶级评论为 1
func (c *Comment) Depth() int {
	if c.ParentID == 0 {
		return 1
	}
	return 2
}

// CreateCommentInput 创建评论的请求参数
 type CreateCommentInput struct {
	PostID    uint   `json:"post_id" binding:"required"`
	ParentID  uint   `json:"parent_id"`
	ReplyToID uint   `json:"reply_to_id"`
	Content   string `json:"content" binding:"required"`
}

// ToComment 将请求参数转换为评论实体，userID 为当前登录用户
func (in *CreateCommentInput) ToComment(userID uint) (*Comment, error) {
	if in == nil {
		return nil, ErrCommentContentEmpty
	}
	comment := &Comment{
		PostID:    in.PostID,
		UserID:    userID,
		ParentID:  in.ParentID,
		RootID:    in.ParentID,
		ReplyToID: in.ReplyToID,
		Content:   in.Content,
		Status:    CommentStatusApproved,
	}
	comment.Normalize()
	if err := comment.Validate(); err != nil {
		return nil, err
	}
	return comment, nil
}

// ListCommentsInput 评论列表查询参数
type ListCommentsInput struct {
	PostID   uint   `form:"post_id" json:"post_id"`
	Status   string `form:"status" json:"status"`
	Keyword  string `form:"keyword" json:"keyword"`
	Page     int    `form:"page" json:"page"`
	PageSize int    `form:"page_size" json:"page_size"`
}

// Normalize 规整分页与状态参数
func (in *ListCommentsInput) Normalize() {
	if in == nil {
		return
	}
	in.Status = strings.TrimSpace(strings.ToLower(in.Status))
	switch in.Status {
	case CommentStatusPending, CommentStatusApproved, CommentStatusSpam:
	default:
		in.Status = ""
	}
	in.Keyword = strings.TrimSpace(in.Keyword)
	if in.Page < 1 {
		in.Page = 1
	}
	if in.PageSize < 1 {
		in.PageSize = CommentDefaultPageSize
	}
	if in.PageSize > CommentMaxPageSize {
		in.PageSize = CommentMaxPageSize
	}
}

// Offset 计算 SQL offset
func (in ListCommentsInput) Offset() int {
	return (in.Page - 1) * in.PageSize
}

// Limit 返回分页大小
func (in ListCommentsInput) Limit() int {
	return in.PageSize
}

// CommentTreeNode 评论树节点，用于前端嵌套渲染
type CommentTreeNode struct {
	Comment  Comment           `json:"comment"`
	Children []*CommentTreeNode `json:"children"`
}

// BuildCommentTree 将扁平评论切片组装为树结构，按创建时间倒序排列
func BuildCommentTree(list []Comment) []*CommentTreeNode {
	if len(list) == 0 {
		return []*CommentTreeNode{}
	}

	nodes := make(map[uint]*CommentTreeNode, len(list))
	for i := range list {
		item := list[i]
		nodes[item.ID] = &CommentTreeNode{Comment: item}
	}

	roots := make([]*CommentTreeNode, 0, len(list))
	for i := range list {
		item := list[i]
		node := nodes[item.ID]
		parent, ok := nodes[item.ParentID]
		if item.ParentID == 0 || !ok {
			roots = append(roots, node)
			continue
		}
		parent.Children = append(parent.Children, node)
	}

	var sortNodes func(nodes []*CommentTreeNode)
	sortNodes = func(nodes []*CommentTreeNode) {
		sort.SliceStable(nodes, func(i, j int) bool {
			return nodes[i].Comment.CreatedAt.After(nodes[j].Comment.CreatedAt)
		})
		for _, node := range nodes {
			sortNodes(node.Children)
		}
	}
	sortNodes(roots)

	return roots
}

// CommentStat 评论统计信息
type CommentStat struct {
	Total    int `json:"total"`
	Approved int `json:"approved"`
	Pending  int `json:"pending"`
	Spam     int `json:"spam"`
}
