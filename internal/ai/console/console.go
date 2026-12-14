// Package console serves the web runtime plane on the canonical /runtime/v1/* surface.
package console

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	pgadapter "xiaodou/dai/internal/ai/adapters/postgres"
	"xiaodou/dai/internal/ai/apikey"
	"xiaodou/dai/internal/ai/asynctask"
	coreidentity "xiaodou/dai/internal/ai/core/identity"
	coreruntime "xiaodou/dai/internal/ai/core/runtime"
	dbgen "xiaodou/dai/internal/ai/db/gen"
	"xiaodou/dai/internal/ai/domain"
	"xiaodou/dai/internal/ai/gateway"
	"xiaodou/dai/internal/ai/imageassets"
	"xiaodou/dai/internal/ai/tokenrefresh"
	"xiaodou/dai/internal/ai/workspace"
	"xiaodou/dai/internal/ai/workspace/ports"
	"xiaodou/dai/internal/auth"
	"xiaodou/dai/internal/config"
)

// TokenVerifier validates a D-AI JWT and returns its claims.
type TokenVerifier interface {
	ParseToken(ctx context.Context, token string) (*auth.Claims, error)
}

// BanChecker reports whether a user or tenant has been banned (real-time revocation).
type BanChecker interface {
	IsBanned(ctx context.Context, userID string) (bool, error)
	IsTenantBanned(ctx context.Context, tenantID string) (bool, error)
}

type runtimeGateway interface {
	Replay(context.Context, gateway.ReplayInput) gateway.ReplayResult
	ExecuteRuntime(http.ResponseWriter, *http.Request, domain.CapabilityType, gateway.RuntimeOverride, *coreidentity.Subject, bool) coreruntime.Result
}

// Deps are the console-plane dependencies assembled in cmd/server.
type Deps struct {
	ImageTaskTTL        func(context.Context) (time.Duration, error)
	AssetLibrary        ports.AssetLibrary
	AssistantRuntime    ports.AssistantRuntime
	PresentationLibrary ports.PresentationLibrary
	TaskSubjects        asynctask.SubjectResolver
	TaskAdmission       assistantTaskAdmission
	Postgres            *pgxpool.Pool
	Redis               *redis.Client
	Logger              *zap.Logger
	Queries             *dbgen.Queries
	TokenVerifier       TokenVerifier
	BanChecker          BanChecker
	HTTPClient          *http.Client
	OAuthCreds          *pgadapter.OAuthCredentialStore
	TokenRefresher      *tokenrefresh.Refresher
	RouteInspector      *pgadapter.RouteInspector
	APIKeyCache         *apikey.Cache
	Gateway             *gateway.Gateway // runtime plane, driven by web runtime chat/image
	GrantChecker        *pgadapter.GroupAccessReader

	WorkspaceModels   workspace.ChatModelReader
	WorkspaceSessions workspace.ChatSessionReader
	WorkspaceManager  workspace.ChatSessionManager
	WorkspaceMessages workspace.ChatMessageManager
	WorkspaceImages   workspace.ImageJobReader

	ImageAssets *imageassets.Service
	AsyncTasks  config.AsyncTaskConfig
}

// Console serves the web runtime endpoints.
type Console struct {
	imageTaskTTL        func(context.Context) (time.Duration, error)
	assetLibrary        ports.AssetLibrary
	assistantRuntime    ports.AssistantRuntime
	presentationLibrary ports.PresentationLibrary
	taskSubjects        asynctask.SubjectResolver
	taskAdmission       assistantTaskAdmission
	postgres            *pgxpool.Pool
	redis               *redis.Client
	logger              *zap.Logger
	queries             *dbgen.Queries
	tokenVerifier       TokenVerifier
	banChecker          BanChecker
	httpClient          *http.Client
	oauthCreds          *pgadapter.OAuthCredentialStore
	tokenRefresher      *tokenrefresh.Refresher
	routeInspector      *pgadapter.RouteInspector
	apiKeyCache         *apikey.Cache
	gateway             runtimeGateway
	grantChecker        *pgadapter.GroupAccessReader

	workspaceModels   workspace.ChatModelReader
	workspaceSessions workspace.ChatSessionReader
	workspaceManager  workspace.ChatSessionManager
	workspaceMessages workspace.ChatMessageManager
	workspaceImages   workspace.ImageJobReader

	imageAssets     *imageassets.Service
	asyncTaskConfig config.AsyncTaskConfig
	asyncTasks      *asynctask.Engine
}

func New(deps Deps) *Console {
	if deps.Logger == nil {
		panic("console: logger is required")
	}
	c := &Console{
		assetLibrary:        deps.AssetLibrary,
		presentationLibrary: deps.PresentationLibrary,
		imageTaskTTL:        deps.ImageTaskTTL,
		assistantRuntime:    deps.AssistantRuntime, taskSubjects: deps.TaskSubjects, taskAdmission: deps.TaskAdmission,
		postgres:       deps.Postgres,
		redis:          deps.Redis,
		logger:         deps.Logger,
		queries:        deps.Queries,
		tokenVerifier:  deps.TokenVerifier,
		banChecker:     deps.BanChecker,
		httpClient:     deps.HTTPClient,
		oauthCreds:     deps.OAuthCreds,
		tokenRefresher: deps.TokenRefresher,
		routeInspector: deps.RouteInspector,
		apiKeyCache:    deps.APIKeyCache,
		gateway:        deps.Gateway,
		grantChecker:   deps.GrantChecker,

		workspaceModels:   deps.WorkspaceModels,
		workspaceSessions: deps.WorkspaceSessions,
		workspaceManager:  deps.WorkspaceManager,
		workspaceMessages: deps.WorkspaceMessages,
		workspaceImages:   deps.WorkspaceImages,

		imageAssets:     deps.ImageAssets,
		asyncTaskConfig: deps.AsyncTasks,
	}
	return c
}

// recoverer turns a panic in a console handler into a standard error envelope.
func (s *Console) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				fields := []zap.Field{
					zap.Any("error", rec),
					zap.Stack("stack"),
					zap.String("method", r.Method),
					zap.String("path", r.URL.Path),
				}
				fields = consoleLogFields(r.Context(), fields...)
				s.logger.Error("runtime request panic",
					fields...,
				)
				writeErr(w, http.StatusInternalServerError, BizErrInternal, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// Routes registers the web runtime endpoints on r.
func (s *Console) Routes(r chi.Router) {
	r.Route("/runtime/v1", s.registerRuntimeRoutes)
}

func (s *Console) registerRuntimeRoutes(r chi.Router) {
	// Auth is performed inside each handler (consoleRuntimeSubject) because it
	// speaks the runtime protocol and shares the pipeline with chat/image serving.
	r.Use(s.recoverer)
	r.Post("/chat/sessions/{sessionID}/messages:stream", s.handleConsoleChatStream)
	r.Post("/presentations/tasks", s.handlePresentationSubmit)
	r.Get("/presentations/tasks", s.handlePresentationTasks)
	r.Get("/presentations/tasks/{taskID}", s.handlePresentationTask)
	r.Post("/chat/sessions/{sessionID}/tasks", s.handleAssistantTaskSubmit)
	r.Get("/chat/sessions/{sessionID}/tasks/{taskID}", s.handleAssistantTaskGet)
	r.Get("/chat/sessions/{sessionID}/tasks/{taskID}/events", s.handleAssistantTaskEvents)
	r.Get("/tasks", s.handlePortalTaskList)
	r.Get("/tasks/{taskID}", s.handlePortalTaskGet)
	r.Post("/tasks/{taskID}/cancel", s.handlePortalTaskCancel)
	r.Delete("/tasks/{taskID}", s.handlePortalTaskDelete)
	r.Post("/images/preview-versions", s.handlePreviewVersions)
	r.Get("/images/models", s.handleConsoleImageModels)
	r.Post("/images/tasks", s.handleConsoleImageCreateTask)
	r.Get("/images/tasks/{taskID}/assets/{index}/{variant}", s.handleConsoleImageTaskAsset)
	r.Get("/images/assets/{assetID}", s.handleConsoleImageEphemeralAsset)
	r.Get("/images/tasks/{taskID}", s.handleConsoleImageGetTask)
	r.Post("/images/tasks/{taskID}/cancel", s.handleConsoleImageCancelTask)
	r.Delete("/images/tasks/{taskID}", s.handleConsoleImageDeleteTask)
}

// writeJSON encodes v as JSON with the given status. Local to the console.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func requestIDFromContext(ctx context.Context) string {
	return middleware.GetReqID(ctx)
}
