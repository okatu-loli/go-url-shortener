// Package handler contains the Gin HTTP layer: routing, validation, and JSON
// responses. It depends on the service layer only.
package handler

import "github.com/gin-gonic/gin"

// errorBody is the consistent JSON error envelope.
type errorBody struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func respondError(c *gin.Context, status int, code, msg string) {
	c.JSON(status, errorBody{Error: msg, Code: code})
}
