package handler

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RouterDeps bundles what the router needs.
type RouterDeps struct {
	Handler     *Handler
	Logger      *slog.Logger
	Health      HealthChecker
	OpenAPIPath string
}

// NewRouter builds the Gin engine with all routes and middleware.
func NewRouter(d RouterDeps) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(Recovery(d.Logger), RequestLogger(d.Logger))

	r.GET("/healthz", d.Handler.Health(d.Health))
	r.GET("/swagger", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(swaggerHTML))
	})
	r.StaticFile("/openapi.yaml", d.OpenAPIPath)

	api := r.Group("/api/v1")
	{
		api.POST("/links", d.Handler.CreateLink)
		api.GET("/links/:code", d.Handler.Stats)
		api.DELETE("/links/:code", d.Handler.DeleteLink)
	}

	r.GET("/:code", d.Handler.Redirect)
	return r
}
