package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// GroupHandler handles admin group management
type GroupHandler struct {
	adminService service.AdminService
}

func NewGroupHandler(adminService service.AdminService) *GroupHandler {
	return &GroupHandler{adminService: adminService}
}

type simpleModeGroupResponse struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Platform    string `json:"platform"`
	Status      string `json:"status"`

	I18n service.GroupI18n `json:"i18n,omitempty"`

	AccountCount            int64     `json:"account_count,omitempty"`
	ActiveAccountCount      int64     `json:"active_account_count,omitempty"`
	RateLimitedAccountCount int64     `json:"rate_limited_account_count,omitempty"`
	SortOrder               int       `json:"sort_order"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

func groupForSimpleMode(group *service.Group) *simpleModeGroupResponse {
	if group == nil {
		return nil
	}
	return &simpleModeGroupResponse{
		ID: group.ID, Name: group.Name, Description: group.Description, Platform: group.Platform,
		Status:             group.Status,
		I18n:               group.I18n,
		AccountCount:       group.AccountCount,
		ActiveAccountCount: group.ActiveAccountCount, RateLimitedAccountCount: group.RateLimitedAccountCount,
		SortOrder: group.SortOrder, CreatedAt: group.CreatedAt, UpdatedAt: group.UpdatedAt,
	}
}

// CreateGroupRequest represents create group request
type CreateGroupRequest struct {
	Name        string            `json:"name" binding:"required"`
	Description string            `json:"description"`
	I18n        service.GroupI18n `json:"i18n"` // 名称与描述的界面语言译文
	Platform    string            `json:"platform" binding:"omitempty,group_platform"`
}

// UpdateGroupRequest represents update group request
type UpdateGroupRequest struct {
	Name        string             `json:"name"`
	Description *string            `json:"description"`
	I18n        *service.GroupI18n `json:"i18n"` // 缺省不修改，传入则整体替换
}

// List handles listing all groups with pagination
// GET /api/v1/admin/groups
func (h *GroupHandler) List(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	platform := c.Query("platform")
	status := c.Query("status")
	search := c.Query("search")
	// 标准化和验证 search 参数
	search = strings.TrimSpace(search)
	if len(search) > 100 {
		search = search[:100]
	}
	sortBy := c.DefaultQuery("sort_by", "sort_order")
	sortOrder := c.DefaultQuery("sort_order", "asc")

	groups, total, err := h.adminService.ListGroups(c.Request.Context(), page, pageSize, platform, status, search, nil, sortBy, sortOrder)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	simpleGroups := make([]simpleModeGroupResponse, 0, len(groups))
	for i := range groups {
		if service.IsGroupBindableInSimpleMode(&groups[i]) {
			simpleGroups = append(simpleGroups, *groupForSimpleMode(&groups[i]))
		}
	}
	response.Paginated(c, simpleGroups, total, page, pageSize)
}

// bound to them even after the group is disabled).
// GET /api/v1/admin/groups/all
func (h *GroupHandler) GetAll(c *gin.Context) {
	platform := c.Query("platform")
	includeInactive := c.Query("include_inactive") == "true"

	var groups []service.Group
	var err error

	if includeInactive {
		groups, err = h.adminService.GetAllGroupsIncludingInactive(c.Request.Context())
	} else if platform != "" {
		groups, err = h.adminService.GetAllGroupsByPlatform(c.Request.Context(), platform)
	} else {
		groups, err = h.adminService.GetAllGroups(c.Request.Context())
	}

	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	simpleGroups := make([]simpleModeGroupResponse, 0, len(groups))
	for i := range groups {
		if service.IsGroupBindableInSimpleMode(&groups[i]) {
			simpleGroups = append(simpleGroups, *groupForSimpleMode(&groups[i]))
		}
	}
	response.Success(c, simpleGroups)
}

// GetByID handles getting a group by ID
// GET /api/v1/admin/groups/:id
func (h *GroupHandler) GetByID(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid group ID")
		return
	}

	group, err := h.adminService.GetGroup(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, groupForSimpleMode(group))
}

// Create handles creating a new group
// POST /api/v1/admin/groups
func (h *GroupHandler) Create(c *gin.Context) {
	var req CreateGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if req.Platform == service.PlatformComposite {
		response.BadRequest(c, "Platform is not supported in simple mode")
		return
	}
	group, err := h.adminService.CreateGroup(c.Request.Context(), &service.CreateGroupInput{
		Name:           req.Name,
		Description:    req.Description,
		I18n:           req.I18n,
		Platform:       req.Platform,
		RateMultiplier: 1, SubscriptionType: service.SubscriptionTypeStandard,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, groupForSimpleMode(group))
}

// Update handles updating a group
// PUT /api/v1/admin/groups/:id
func (h *GroupHandler) Update(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid group ID")
		return
	}

	var req UpdateGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	group, err := h.adminService.UpdateGroup(c.Request.Context(), groupID, &service.UpdateGroupInput{
		Name:        req.Name,
		Description: req.Description,
		I18n:        req.I18n,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, groupForSimpleMode(group))
}

// Delete handles deleting a group
// DELETE /api/v1/admin/groups/:id
func (h *GroupHandler) Delete(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid group ID")
		return
	}

	err = h.adminService.DeleteGroupIfEmpty(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Group deleted successfully"})
}
