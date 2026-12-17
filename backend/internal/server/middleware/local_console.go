package middleware

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// LocalConsole checks the actual transport peer. A container may additionally
// trust its one loopback-publishing bridge gateway, never an entire subnet.
// Forwarding headers cannot grant access to the passwordless console.
func LocalConsole() gin.HandlerFunc {
	peer, _ := netip.ParseAddr(os.Getenv("LITE_LOCAL_PEER"))
	return func(c *gin.Context) {
		if !localConsoleRequest(c.Request, peer) {
			AbortWithError(c, http.StatusForbidden, "LOCAL_ONLY", "Open the console on this computer using its loopback address.")
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
}

func localConsoleRequest(r *http.Request, bridge netip.Addr) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return false
	}
	src, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || (!src.Addr().Unmap().IsLoopback() &&
		!(bridge.IsPrivate() && bridge == src.Addr().Unmap())) {
		return false
	}
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Real-IP"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	origin := r.Header.Get("Origin")
	if origin != "" && !strings.EqualFold(origin, scheme+r.Host) {
		return false
	}
	// Browsers send Origin on mutations. Non-browser clients must explicitly
	// identify the request so simple cross-site form posts cannot change state.
	return r.Method == http.MethodGet || r.Method == http.MethodHead ||
		origin != "" || r.Header.Get("X-Lite-Console") == "1"
}

// The gateway still needs an owner ID for API keys, usage and concurrency.
// No session or login credential is created or accepted here.
func NewLocalOwnerMiddleware(users *service.UserService) AdminAuthMiddleware {
	return func(c *gin.Context) {
		owner, err := users.GetFirstAdmin(c.Request.Context())
		if err != nil || owner == nil || !owner.IsActive() {
			AbortWithError(c, http.StatusServiceUnavailable, "OWNER_UNAVAILABLE", "Local workspace unavailable")
			return
		}
		c.Set(string(ContextKeyUser), AuthSubject{UserID: owner.ID, Concurrency: owner.Concurrency})
		c.Set(string(ContextKeyUserRole), owner.Role)
		c.Next()
	}
}
