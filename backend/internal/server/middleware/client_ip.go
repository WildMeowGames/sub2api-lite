package middleware

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/gin-gonic/gin"
)

func SecurityClientIP(c *gin.Context) string {
	return ip.GetTrustedClientIP(c)
}
