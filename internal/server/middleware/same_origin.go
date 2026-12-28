package middleware

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/bestruirui/octopus/internal/server/resp"
	"github.com/gin-gonic/gin"
)

// SameOrigin 对浏览器发起的写操作执行同源校验。
// 严格以请求的 Host 头为基准（不信任未配置可信代理下的 X-Forwarded-Host）。
func SameOrigin() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}

		origin := strings.TrimSpace(c.GetHeader("Origin"))
		referer := strings.TrimSpace(c.GetHeader("Referer"))
		secFetchSite := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")))

		if strings.EqualFold(origin, "null") {
			resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
			c.Abort()
			return
		}
		if secFetchSite == "cross-site" {
			resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
			c.Abort()
			return
		}
		if origin == "" && referer == "" && secFetchSite == "" {
			c.Next()
			return
		}

		if secFetchSite != "" {
			switch secFetchSite {
			case "same-origin", "none":
			case "same-site":
				if origin == "" && referer == "" {
					resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
					c.Abort()
					return
				}
			default:
				resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
				c.Abort()
				return
			}
		}

		if origin != "" {
			if !sameOriginHostMatch(origin, c.Request.Host) {
				resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
				c.Abort()
				return
			}
		} else if referer != "" {
			if !sameOriginHostMatch(referer, c.Request.Host) {
				resp.Error(c, http.StatusForbidden, "cross-origin write rejected")
				c.Abort()
				return
			}
		}

		c.Next()
	}
}

func sameOriginHostMatch(rawURL, reqHost string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return false
	}
	uHost := strings.TrimSpace(u.Host)
	rHost := strings.TrimSpace(reqHost)
	if uHost == "" || rHost == "" {
		return false
	}

	uName, uPort, ok := splitNormalizedHostPort(uHost)
	if !ok {
		return false
	}
	rName, rPort, ok := splitNormalizedHostPort(rHost)
	if !ok {
		return false
	}
	if uName != rName {
		return false
	}
	if uPort == rPort {
		return true
	}

	defaultPort := "80"
	if scheme == "https" {
		defaultPort = "443"
	}
	if rPort == "" && uPort == defaultPort {
		return true
	}
	if uPort == "" && rPort == defaultPort {
		return true
	}
	return false
}

func splitNormalizedHostPort(hostport string) (host, port string, ok bool) {
	if strings.HasPrefix(hostport, "[") {
		if strings.HasSuffix(hostport, "]") {
			return strings.ToLower(strings.Trim(hostport, "[]")), "", true
		}
		h, p, err := net.SplitHostPort(hostport)
		if err != nil {
			return "", "", false
		}
		return strings.ToLower(strings.Trim(h, "[]")), p, true
	}
	if strings.Contains(hostport, ":") {
		h, p, err := net.SplitHostPort(hostport)
		if err != nil {
			return "", "", false
		}
		return strings.ToLower(h), p, true
	}
	return strings.ToLower(hostport), "", true
}
