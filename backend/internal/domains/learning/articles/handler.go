package articles

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/LinearBits/linear-bits/shared/httproute"
	"github.com/LinearBits/linear-bits/shared/httputil"
	"github.com/LinearBits/linear-learn/internal/platform/audit"
	"github.com/LinearBits/linear-learn/internal/platform/database"
	"github.com/LinearBits/linear-learn/internal/platform/identitykit"
)

// AuditLogger records privileged article mutations via Core audit ports.
type AuditLogger interface {
	RecordAudit(ctx context.Context, actor *identitykit.Profile, r *http.Request, action, recordID, summary string)
}

// Handler serves Learn's article reader and article studio endpoints backed by learn.articles.
type Handler struct {
	db    *database.DB
	auth  identitykit.Authenticator
	audit AuditLogger
}

// Option configures optional dependencies on Handler.
type Option func(*Handler)

// WithAuditLogger attaches an audit logger for article studio mutations.
func WithAuditLogger(a AuditLogger) Option {
	return func(h *Handler) { h.audit = a }
}

// NewHandler constructs an articles HTTP handler.
func NewHandler(db *database.DB, auth identitykit.Authenticator, opts ...Option) *Handler {
	h := &Handler{db: db, auth: auth}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	return h
}

// Register mounts public published article routes and admin article studio routes.
func (h *Handler) Register(mux httproute.Router) {
	pub := httproute.With(mux, httproute.Access(httproute.Public))
	pub.HandleFunc("GET /api/articles/published", h.handlePublishedArticles)

	admin := httproute.With(mux, httproute.Access(httproute.Staff))
	admin.HandleFunc("GET /api/admin/youtube/articles", h.handleAdminListArticles)
	admin.HandleFunc("PUT /api/admin/youtube/articles/{slug}", h.handleAdminUpsertArticle)
	admin.HandleFunc("PATCH /api/admin/youtube/articles/{slug}/status", h.handleAdminPatchStatus)
	admin.HandleFunc("DELETE /api/admin/youtube/articles/{slug}", h.handleAdminDeleteArticle)
}

func (h *Handler) handlePublishedArticles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if h.db == nil || h.db.Pool() == nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"articles":     []PublicArticle{},
			"statusBySlug": map[string]string{},
		})
		return
	}
	published, statusBySlug, err := LoadPublicArticles(r.Context(), h.db.Pool())
	if err != nil {
		httputil.LogAndWriteErrForRequest(w, r, err, http.StatusServiceUnavailable, "could not load articles")
		return
	}
	if published == nil {
		published = []PublicArticle{}
	}
	if statusBySlug == nil {
		statusBySlug = map[string]string{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"articles":     published,
		"statusBySlug": statusBySlug,
	})
}

func (h *Handler) requireAdminActor(w http.ResponseWriter, r *http.Request) (*identitykit.Profile, bool) {
	return identitykit.AuthenticateAdmin(w, r, h.auth)
}

func (h *Handler) handleAdminListArticles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := h.requireAdminActor(w, r); !ok {
		return
	}
	if h.db == nil || h.db.Pool() == nil {
		httputil.WriteJSON(w, http.StatusOK, map[string]any{"articles": []ArticleRecord{}})
		return
	}
	items, err := LoadAdminArticles(r.Context(), h.db.Pool())
	if err != nil {
		httputil.LogAndWriteErrForRequest(w, r, err, http.StatusServiceUnavailable, "could not list articles")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"articles": items})
}

func (h *Handler) handleAdminUpsertArticle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := h.requireAdminActor(w, r)
	if !ok {
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	if !validSlug(slug) {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_slug", "invalid article slug")
		return
	}
	var in UpsertInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_json", "invalid article payload")
		return
	}
	if h.db == nil || h.db.Pool() == nil {
		httputil.WriteErrForRequest(w, r, http.StatusServiceUnavailable, "unavailable", "database unavailable")
		return
	}
	saved, err := UpsertArticle(r.Context(), h.db.Pool(), slug, in)
	if err != nil {
		writeMutationError(w, r, err)
		return
	}
	h.recordAudit(r.Context(), actor, audit.ActionUpdate, slug, "Saved article "+slug)
	httputil.WriteJSON(w, http.StatusOK, saved)
}

func (h *Handler) handleAdminPatchStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := h.requireAdminActor(w, r)
	if !ok {
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	if !validSlug(slug) {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_slug", "invalid article slug")
		return
	}
	var in StatusPatchInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_json", "invalid status payload")
		return
	}
	if h.db == nil || h.db.Pool() == nil {
		httputil.WriteErrForRequest(w, r, http.StatusServiceUnavailable, "unavailable", "database unavailable")
		return
	}
	saved, err := PatchArticleStatus(r.Context(), h.db.Pool(), slug, in)
	if err != nil {
		writeMutationError(w, r, err)
		return
	}
	h.recordAudit(r.Context(), actor, audit.ActionPublish, slug, "Updated article status "+slug)
	httputil.WriteJSON(w, http.StatusOK, saved)
}

func (h *Handler) handleAdminDeleteArticle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := h.requireAdminActor(w, r)
	if !ok {
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	if !validSlug(slug) {
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_slug", "invalid article slug")
		return
	}
	if h.db == nil || h.db.Pool() == nil {
		httputil.WriteErrForRequest(w, r, http.StatusServiceUnavailable, "unavailable", "database unavailable")
		return
	}
	if err := DeleteArticle(r.Context(), h.db.Pool(), slug); err != nil {
		writeMutationError(w, r, err)
		return
	}
	h.recordAudit(r.Context(), actor, audit.ActionDelete, slug, "Deleted article "+slug)
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"deleted": slug})
}

func (h *Handler) recordAudit(ctx context.Context, actor *identitykit.Profile, action, id, summary string) {
	if h.audit == nil || actor == nil {
		return
	}
	h.audit.RecordAudit(ctx, actor, nil, action, id, summary)
}

func writeMutationError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInvalidArticleInput):
		httputil.WriteErrForRequest(w, r, http.StatusBadRequest, "invalid_expected_updated_at", "expectedUpdatedAt must be an RFC3339 timestamp")
	case errors.Is(err, ErrArticleNotFound):
		httputil.WriteErrForRequest(w, r, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrArticleConflict):
		httputil.WriteErrForRequest(w, r, http.StatusConflict, "conflict", err.Error())
	default:
		httputil.LogAndWriteErrForRequest(w, r, err, http.StatusInternalServerError, "could not update article")
	}
}
