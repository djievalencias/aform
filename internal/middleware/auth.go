package middleware

import (
	"net/http"

	"github.com/devops-institute/aform/internal/cache"
	"github.com/gin-gonic/gin"
)

func RequireAuth(store cache.SessionStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		sessionID, err := c.Cookie("session_id")
		if err != nil || sessionID == "" {
			c.Redirect(http.StatusFound, "/admin/login")
			c.Abort()
			return
		}

		session, err := store.GetSession(c.Request.Context(), sessionID)
		if err != nil || session == nil {
			c.Redirect(http.StatusFound, "/admin/login")
			c.Abort()
			return
		}

		// Store admin info in context
		if adminID, ok := session["admin_id"]; ok {
			c.Set("admin_id", int(adminID.(float64)))
		}
		if email, ok := session["email"]; ok {
			c.Set("email", email.(string))
		}

		c.Next()
	}
}
