package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/securityaudit"
)

// AdminHandlers contains all admin-related HTTP handlers
type AdminHandlers struct {
	Dashboard             *admin.DashboardHandler
	Group                 *admin.GroupHandler
	Account               *admin.AccountHandler
	Backup                *admin.BackupHandler
	OAuth                 *admin.OAuthHandler
	OpenAIOAuth           *admin.OpenAIOAuthHandler
	GeminiOAuth           *admin.GeminiOAuthHandler
	AntigravityOAuth      *admin.AntigravityOAuthHandler
	GrokOAuth             *admin.GrokOAuthHandler
	CNProvider            *admin.CNProviderHandler
	Proxy                 *admin.ProxyHandler
	Setting               *admin.SettingHandler
	Ops                   *admin.OpsHandler
	System                *admin.SystemHandler
	ErrorPassthrough      *admin.ErrorPassthroughHandler
	TLSFingerprintProfile *admin.TLSFingerprintProfileHandler
	ScheduledTest         *admin.ScheduledTestHandler
	ContentModeration     *admin.ContentModerationHandler
	PromptAudit           *securityaudit.PromptAdminHandler
}

// Handlers contains all HTTP handlers
type Handlers struct {
	Workspace     *WorkspaceHandler
	Usage         *UsageHandler
	Admin         *AdminHandlers
	Gateway       *GatewayHandler
	OpenAIGateway *OpenAIGatewayHandler
	Setting       *SettingHandler
	AsyncImage    *AsyncImageHandler
	BatchImage    *BatchImageHandler
}

// BuildInfo contains build-time information
type BuildInfo struct {
	Version   string
	BuildType string // "source" for manual builds, "release" for CI builds
}
