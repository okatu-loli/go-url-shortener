package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/okatu-loli/go-url-shortener/internal/domain"
	"github.com/okatu-loli/go-url-shortener/internal/service"
)

// Handler holds dependencies for HTTP handlers.
type Handler struct {
	svc     *service.Service
	baseURL string
}

// New builds a Handler.
func New(svc *service.Service, baseURL string) *Handler {
	return &Handler{svc: svc, baseURL: baseURL}
}

type createRequest struct {
	URL         string `json:"url"`
	CustomAlias string `json:"custom_alias"`
}

type createResponse struct {
	Code      string `json:"code"`
	ShortURL  string `json:"short_url"`
	LongURL   string `json:"long_url"`
	Clicks    int64  `json:"clicks"`
	CreatedAt string `json:"created_at"`
}

// CreateLink handles POST /api/v1/links.
func (h *Handler) CreateLink(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}
	link, err := h.svc.Create(c.Request.Context(), req.URL, req.CustomAlias)
	if err != nil {
		h.mapError(c, err)
		return
	}
	c.JSON(http.StatusCreated, createResponse{
		Code:      link.Code,
		ShortURL:  h.baseURL + "/" + link.Code,
		LongURL:   link.LongURL,
		Clicks:    link.Clicks,
		CreatedAt: link.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

// Redirect handles GET /:code.
func (h *Handler) Redirect(c *gin.Context) {
	code := c.Param("code")
	longURL, err := h.svc.Resolve(c.Request.Context(), code)
	if err != nil {
		h.mapError(c, err)
		return
	}
	// 302 (not 301) so browsers don't cache the redirect and every click counts.
	c.Redirect(http.StatusFound, longURL)
}

// Stats handles GET /api/v1/links/:code.
func (h *Handler) Stats(c *gin.Context) {
	code := c.Param("code")
	link, err := h.svc.Stats(c.Request.Context(), code)
	if err != nil {
		h.mapError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":       link.Code,
		"long_url":   link.LongURL,
		"clicks":     link.Clicks,
		"created_at": link.CreatedAt,
	})
}

// DeleteLink handles DELETE /api/v1/links/:code.
func (h *Handler) DeleteLink(c *gin.Context) {
	code := c.Param("code")
	if err := h.svc.Delete(c.Request.Context(), code); err != nil {
		h.mapError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) mapError(c *gin.Context, err error) {
	var ve *service.ValidationError
	switch {
	case errors.As(err, &ve):
		respondError(c, http.StatusBadRequest, "validation_error", ve.Error())
	case errors.Is(err, domain.ErrNotFound):
		respondError(c, http.StatusNotFound, "not_found", "link not found")
	case errors.Is(err, domain.ErrAliasTaken):
		respondError(c, http.StatusConflict, "alias_taken", "custom alias already in use")
	default:
		respondError(c, http.StatusInternalServerError, "internal_error", "something went wrong")
	}
}

// HealthChecker is satisfied by anything that can report readiness.
type HealthChecker func(ctx context.Context) error

// Health handles GET /healthz.
func (h *Handler) Health(check HealthChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := check(c.Request.Context()); err != nil {
			respondError(c, http.StatusServiceUnavailable, "unhealthy", err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}
