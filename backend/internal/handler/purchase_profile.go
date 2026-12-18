package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const purchaseProfileKey = "lite_purchase_profile"

type purchaseProfile struct {
	Email    string `json:"email"`
	Contact  string `json:"contact"`
	Password string `json:"password"`
}

var (
	purchaseEmail = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	shortQQ       = regexp.MustCompile(`^[0-9]{5}$`)
)

// The optional password is for order lookup. Only reject obvious numeric patterns.
func weakOrderPassword(password string) bool {
	if len(password) < 2 || password[0] < '0' || password[0] > '9' {
		return false
	}
	return strings.Contains("0123456789", password) ||
		strings.Contains("9876543210", password) ||
		strings.Trim(password, password[:1]) == ""
}

func (p purchaseProfile) invalidField() string {
	if p.Email != "" && !purchaseEmail.MatchString(p.Email) {
		return "email"
	}
	// The generic contact field uses JS string length. QQ-specific shops also accept 5 digits.
	n := len(utf16.Encode([]rune(p.Contact)))
	if n > 64 || (n > 0 && n < 6 && !shortQQ.MatchString(p.Contact)) {
		return "contact"
	}
	if weakOrderPassword(p.Password) {
		return "password"
	}
	return ""
}

// Called by the local profile dialog and a user-initiated checkout only.
func (h *WorkspaceHandler) purchaseProfile(ctx context.Context) (purchaseProfile, error) {
	value, err := h.settings.GetValue(ctx, purchaseProfileKey)
	if errors.Is(err, service.ErrSettingNotFound) {
		return purchaseProfile{}, nil
	}
	if err != nil {
		return purchaseProfile{}, err
	}
	plain, err := h.cipher.Decrypt(value)
	var profile purchaseProfile
	if err != nil || json.Unmarshal([]byte(plain), &profile) != nil {
		return purchaseProfile{}, errors.New("invalid purchase profile")
	}
	return profile, nil
}

func (h *WorkspaceHandler) ReadPurchaseProfile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	profile, err := h.purchaseProfile(c.Request.Context())
	if err != nil {
		response.InternalError(c, "Unable to load purchase profile")
		return
	}
	response.Success(c, profile)
}

func (h *WorkspaceHandler) SavePurchaseProfile(c *gin.Context) {
	var profile purchaseProfile
	if err := c.ShouldBindJSON(&profile); err != nil {
		response.BadRequest(c, "Invalid purchase profile")
		return
	}
	profile.Email = strings.TrimSpace(profile.Email)
	profile.Contact = strings.TrimSpace(profile.Contact)
	if field := profile.invalidField(); field != "" {
		response.ErrorWithDetails(c, http.StatusBadRequest, "Invalid purchase profile", field, nil)
		return
	}
	ctx := c.Request.Context()
	var err error
	if profile == (purchaseProfile{}) {
		err = h.settings.Delete(ctx, purchaseProfileKey)
	} else {
		plain, _ := json.Marshal(profile)
		var sealed string
		sealed, err = h.cipher.Encrypt(string(plain))
		if err == nil {
			err = h.settings.Set(ctx, purchaseProfileKey, sealed)
		}
	}
	if err != nil {
		response.InternalError(c, "Unable to save purchase profile")
		return
	}
	response.Success(c, gin.H{"saved": true})
}
