package admin

import (
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func authEvent(c *gin.Context) *service.LiteActivity {
	value, _ := c.Get("lite.authorization")
	event, _ := value.(*service.LiteActivity)
	return event
}

func recordAuthFailure(c *gin.Context, err error, reason string) {
	if event := authEvent(c); event != nil {
		event.Failure(err, reason)
		if _, file, line, ok := runtime.Caller(2); ok {
			event.Info.FailureAt = filepath.Base(file) + ":" + strconv.Itoa(line)
		}
	}
}

func authFailure(c *gin.Context, err error, reason string) {
	recordAuthFailure(c, err, reason)
}
func writeAuthFailure(c *gin.Context, err error) {
	recordAuthFailure(c, err, "request_failed")
	response.ErrorFrom(c, err)
}

func authFields(c *gin.Context, result *service.OpenAITokenInfo) {
	event := authEvent(c)
	if event == nil || result == nil {
		return
	}
	for _, field := range []struct {
		name    string
		present bool
	}{
		{"access_token", result.AccessToken != ""},
		{"refresh_token", result.RefreshToken != ""},
		{"account_id", result.ChatGPTAccountID != ""},
		{"email", result.Email != ""},
	} {
		if field.present {
			event.Info.Returned = append(event.Info.Returned, field.name)
		} else {
			event.Info.Missing = append(event.Info.Missing, field.name)
		}
	}
}
