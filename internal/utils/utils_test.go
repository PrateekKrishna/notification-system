package utils

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestClientIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name, proxies, header, want string
	}{
		{"trusts nobody by default", "", "", "100.64.0.2"},
		{"reads X-Forwarded-For from a trusted proxy", "100.64.0.0/10", "", "203.0.113.9"},
		{"prefers the platform header", "100.64.0.0/10", "X-Real-IP", "198.51.100.7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TRUSTED_PROXIES", tt.proxies)
			t.Setenv("CLIENT_IP_HEADER", tt.header)
			c, router := gin.CreateTestContext(httptest.NewRecorder())
			if err := TrustProxies(router); err != nil {
				t.Fatal(err)
			}
			c.Request = httptest.NewRequest("POST", "/", nil)
			c.Request.RemoteAddr = "100.64.0.2:1234"
			c.Request.Header.Set("X-Forwarded-For", "203.0.113.9")
			c.Request.Header.Set("X-Real-IP", "198.51.100.7")
			if got := c.ClientIP(); got != tt.want {
				t.Errorf("ClientIP() = %s, want %s", got, tt.want)
			}
		})
	}
}
