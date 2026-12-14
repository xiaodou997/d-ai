package transport

import (
	"github.com/danielgtaylor/huma/v2"

	"xiaodou/dai/internal/ai/workspace"
	"xiaodou/dai/internal/ai/workspace/ports"
)

// WorkspaceHTTPDeps is the shared dependency boundary for tenant and
// end-user workspace routes. The module owns both auth groups while handlers
// keep scope derived from JWT claims.
type WorkspaceHTTPDeps struct {
	Diagnostics         ports.DiagnosticLibrary
	ProjectLibrary      ports.ProjectLibrary
	PresentationLibrary ports.PresentationLibrary
	ImageRetention      ports.ImageRetention
	AssetLibrary        ports.AssetLibrary
	AdminAuth           HTTPAuthDeps
	AssistantQueries    ports.AssistantQueries
	AssistantCommands   ports.AssistantCommands
	AssistantSharing    ports.AssistantSharing
	TenantAuth          HTTPAuthDeps
	UserAuth            HTTPAuthDeps
	WorkspaceOverview   workspace.OverviewReader
	WorkspaceModels     workspace.ChatModelReader
	WorkspaceSessions   workspace.ChatSessionReader
	WorkspaceManager    workspace.ChatSessionManager
	WorkspaceImages     workspace.ImageJobReader
	DashboardQueries    DashboardQueryReader
	UsageQueries        UsageQueryReader
}

// RegisterWorkspace owns tenant and end-user authenticated workspace routes.
func RegisterWorkspace(api huma.API, d WorkspaceHTTPDeps) {
	tenant := huma.NewGroup(api)
	tenant.UseMiddleware(tenantUserAuth(api, d.TenantAuth))
	registerTenantSelfWorkspace(tenant, d)
	registerDiagnosticRoutes(tenant, d.Diagnostics, "/api/v1/tenants/me/workspace", "tenant", false)
	registerAssetRoutes(tenant, d.AssetLibrary, "/api/v1/tenants/me/workspace", "tenant")
	tenantAssistants := huma.NewGroup(api)
	tenantAssistants.UseMiddleware(tenantUserSensitiveAuth(api, d.TenantAuth))
	registerAssistantRoutes(tenantAssistants, d.AssistantQueries, d.AssistantCommands, "/api/v1/tenants/me/workspace", "tenant")
	registerAssistantSharingRoutes(tenantAssistants, d.AssistantSharing, "/api/v1/tenants/me/workspace", "tenant")

	user := huma.NewGroup(api)
	user.UseMiddleware(endUserAuth(api, d.UserAuth))
	registerUserSelfWorkspace(user, d)
	registerDiagnosticRoutes(user, d.Diagnostics, "/api/v1/users/me/workspace", "user", false)
	registerProjectRoutes(user, d.ProjectLibrary)
	registerPresentationRoutes(user, d.PresentationLibrary)
	registerAssetRoutes(user, d.AssetLibrary, "/api/v1/users/me/workspace", "user")
	registerAssistantRoutes(user, d.AssistantQueries, d.AssistantCommands, "/api/v1/users/me/workspace", "user")
	registerAssistantSharingRoutes(user, d.AssistantSharing, "/api/v1/users/me/workspace", "user")
	admin := huma.NewGroup(api)
	admin.UseMiddleware(platformUserAuth(api, d.AdminAuth))
	registerImageRetention(admin, d.ImageRetention)
	registerDiagnosticRoutes(admin, d.Diagnostics, "/api/v1/admin/workspace", "admin", true)
	diagnosticRead := huma.NewGroup(api)
	diagnosticRead.UseMiddleware(platformUserAuth(api, d.AdminAuth))
	diagnosticRead.UseMiddleware(requireRecentAuth(api, d.AdminAuth.RecentAuth))
	registerDiagnosticRead(diagnosticRead, d.Diagnostics)
	registerAssistantRoutes(admin, d.AssistantQueries, d.AssistantCommands, "/api/v1/admin/workspace", "admin")
	registerAssistantSharingRoutes(admin, d.AssistantSharing, "/api/v1/admin/workspace", "admin")
}
