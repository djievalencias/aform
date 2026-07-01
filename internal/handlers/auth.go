package handlers

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/devops-institute/aform/internal/cache"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	db    *sql.DB
	store cache.SessionStore
}

func NewAuthHandler(db *sql.DB, store cache.SessionStore) *AuthHandler {
	return &AuthHandler{db: db, store: store}
}

func (h *AuthHandler) LoginPage(c *gin.Context) {
	c.HTML(http.StatusOK, "login.html", gin.H{})
}

func (h *AuthHandler) Login(c *gin.Context) {
	email := c.PostForm("email")
	password := c.PostForm("password")

	var id int
	var passwordHash string
	err := h.db.QueryRow(
		`SELECT id, password_hash FROM admins WHERE email = $1`, email,
	).Scan(&id, &passwordHash)
	if err != nil {
		c.HTML(http.StatusOK, "login.html", gin.H{"Error": "Invalid email or password"})
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		c.HTML(http.StatusOK, "login.html", gin.H{"Error": "Invalid email or password"})
		return
	}

	sessionID := uuid.New().String()
	sessionData := map[string]interface{}{
		"admin_id": id,
		"email":    email,
	}
	if err := h.store.SetSession(c.Request.Context(), sessionID, sessionData, 24*time.Hour); err != nil {
		c.HTML(http.StatusInternalServerError, "login.html", gin.H{"Error": "Failed to create session"})
		return
	}

	c.SetCookie("session_id", sessionID, 86400, "/", "", false, true)
	c.Redirect(http.StatusFound, "/admin/dashboard")
}

func (h *AuthHandler) Logout(c *gin.Context) {
	sessionID, _ := c.Cookie("session_id")
	if sessionID != "" {
		_ = h.store.DeleteSession(c.Request.Context(), sessionID)
	}
	c.SetCookie("session_id", "", -1, "/", "", false, true)
	c.Redirect(http.StatusFound, "/admin/login")
}
