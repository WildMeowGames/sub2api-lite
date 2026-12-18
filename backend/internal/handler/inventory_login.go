package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (h *WorkspaceHandler) prepareLoginMaterial(data map[string]any) (map[string]any, error) {
	raw, _ := data["content"].(string)
	if h.cipher == nil {
		return nil, service.BookError("登录资料存储不可用")
	}
	items := []map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		input, err := service.ParseLiteLogin(line, "")
		if err != nil {
			return nil, service.BookError("请每行填写邮箱----密码----2FA")
		}
		sealed, err := h.cipher.Encrypt(line)
		if err != nil {
			return nil, service.BookError("无法保存登录资料")
		}
		fingerprint := sha256.Sum256([]byte(line))
		items = append(items, map[string]string{"email": input.Email, "sealed": sealed, "fingerprint": hex.EncodeToString(fingerprint[:])})
	}
	if len(items) == 0 {
		return nil, service.BookError("请填写登录资料")
	}
	return map[string]any{"items": items}, nil
}
