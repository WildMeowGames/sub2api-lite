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
		"quantity": 2, "amount": 93, "payment_fee": "0.03", "at": "2005-01-01", "items": []string{
			" sample-private-line ", "second line"}}
	p, err := h.preparePurchase(data)
	require.NoError(t, err)
	require.Equal(t, "wzyp", p["platform"])
	require.Equal(t, "示例", p["shop"])
	require.Equal(t, int64(93), p["amount"])
	require.NotContains(t, p, "payment_fee")
	require.NotContains(t, p, "at")
	raw, _ := json.Marshal(p)
	require.NotContains(t, string(raw), "sample-private-line")
	line, err := cipher.Decrypt(p["sealed"].([]string)[0])
	require.NoError(t, err)
	require.Equal(t, "sample-private-line", line)
	retry, err := h.preparePurchase(data)
	require.NoError(t, err)
	require.Equal(t, p["fingerprints"], retry["fingerprints"])
	require.NotEqual(t, p["sealed"], retry["sealed"])
	for k, v := range map[string]any{"quantity": 3, "amount": -1, "items": []string{line, " " + line + " "}, "url": "https://invalid.invalid"} {
		prev := data[k]
		data[k] = v
		_, err = h.preparePurchase(data)
		require.Error(t, err, k)
		data[k] = prev
	}
	delete(data, "amount")
	_, err = h.preparePurchase(data)
	require.ErrorContains(t, err, "总额")
	data["amount"] = nil
	_, err = h.preparePurchase(data)
	require.ErrorContains(t, err, "总额")
	data["amount"] = 0
	free, err := h.preparePurchase(data)
	require.NoError(t, err)
	require.Equal(t, int64(0), free["amount"])
	for _, kind := range []string{"account", "phone"} {
		_, err = h.preparePurchase(map[string]any{"shop": "测试", "product": kind, "quantity": 3, "amount": 100})
		require.ErrorContains(t, err, "交付")
	}
	manual, err := h.preparePurchase(map[string]any{"shop": "测试", "product": "account", "quantity": 1, "amount": 100, "items": []string{"a----b----c"}})
	require.NoError(t, err)
	require.Equal(t, "manual", manual["platform"])
	require.Len(t, manual["sealed"], 1)
	_, err = h.preparePurchase(map[string]any{"shop": "测试", "product": "fee", "quantity": 1, "amount": 100})
	require.ErrorContains(t, err, "类别")
	for _, bad := range []string{"", "a--b--c", "a----b----", "a----b----c----d", "a-----b----c", "发货格式是：a----b----c", line} {
		require.False(t, validPurchaseLine("account", bad))
	}
	for _, value := range []string{"one code", "https://example.invalid/custom", "123"} {
		require.True(t, validPurchaseLine("phone", value))
	}
	for _, bad := range []string{"", "a\nb", "a\rb", "\x00"} {
		require.False(t, validPurchaseLine("phone", bad))
	}
}
