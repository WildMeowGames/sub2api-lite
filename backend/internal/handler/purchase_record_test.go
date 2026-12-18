package handler

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/stretchr/testify/require"
)

func TestPurchaseManual(t *testing.T) {
	cfg := &config.Config{}
	cfg.Totp.EncryptionKey = strings.Repeat("73", 32)
	cipher, err := repository.NewAESEncryptor(cfg)
	require.NoError(t, err)
	h := &WorkspaceHandler{cipher: cipher}
	data := map[string]any{"shop": " 示例 ", "product": "phone", "source_id": "ldxp-demo", "url": "https://wzyp.cn/item/test",
		"quantity": 2, "amount": 93, "payment_fee": "0.03", "items": []string{" sample-private-line ", "second-line"}}
	p, err := h.preparePurchase(data)
	require.NoError(t, err)
	require.Equal(t, "wzyp", p["platform"])
	require.Equal(t, "示例", p["shop"])
	require.Equal(t, int64(93), p["amount"])
	require.Equal(t, "0.03", p["payment_fee"])
	raw, _ := json.Marshal(p)
	require.NotContains(t, string(raw), "sample-private-line")
	line, err := cipher.Decrypt(p["sealed"].([]string)[0])
	require.NoError(t, err)
	require.Equal(t, "sample-private-line", line)
	retry, err := h.preparePurchase(data)
	require.NoError(t, err)
	require.Equal(t, p["fingerprints"], retry["fingerprints"])
	require.NotEqual(t, p["sealed"], retry["sealed"])
	for k, v := range map[string]any{"quantity": 3, "amount": 0, "payment_fee": "1.00", "at": "bad", "items": []string{"a", " a "}, "url": "https://invalid.invalid"} {
		prev := data[k]
		data[k] = v
		_, err = h.preparePurchase(data)
		require.Error(t, err, k)
		data[k] = prev
	}
	manual, err := h.preparePurchase(map[string]any{"shop": "测试", "product": "account", "quantity": 3, "amount": 100})
	require.NoError(t, err)
	require.Equal(t, "manual", manual["platform"])
	require.Empty(t, manual["sealed"])
}
