package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestAuth_LoginPage_RendersOK(t *testing.T) {
	r := newTestEngine(t)
	h := NewAuthHandler(nil, &mockSessionStore{})
	r.GET("/login", h.LoginPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/login", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAuth_Login_Success_SetsCookieAndRedirects(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	hashed, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	require.NoError(t, err)
	mock.ExpectQuery(`SELECT id, password_hash FROM admins WHERE email`).
		WithArgs("admin@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"id", "password_hash"}).AddRow(7, string(hashed)))

	var storedData map[string]interface{}
	store := &mockSessionStore{
		setSession: func(_ context.Context, _ string, data map[string]interface{}, ttl time.Duration) error {
			storedData = data
			assert.Equal(t, 24*time.Hour, ttl)
			return nil
		},
	}

	r := newTestEngine(t)
	h := NewAuthHandler(db, store)
	r.POST("/login", h.Login)

	req := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader("email=admin@example.com&password=hunter2"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/dashboard", w.Header().Get("Location"))
	assert.Contains(t, w.Header().Get("Set-Cookie"), "session_id=")
	assert.Equal(t, 7, int(storedData["admin_id"].(int)))
	assert.Equal(t, "admin@example.com", storedData["email"])
}

func TestAuth_Login_UnknownEmail_RendersError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	mock.ExpectQuery(`SELECT id, password_hash FROM admins WHERE email`).
		WithArgs("ghost@example.com").
		WillReturnError(errors.New("sql: no rows in result set"))

	r := newTestEngine(t)
	h := NewAuthHandler(db, &mockSessionStore{})
	r.POST("/login", h.Login)

	req := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader("email=ghost@example.com&password=irrelevant"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Invalid email or password")
}

func TestAuth_Login_WrongPassword_RendersError(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	hashed, err := bcrypt.GenerateFromPassword([]byte("correct"), bcrypt.MinCost)
	require.NoError(t, err)
	mock.ExpectQuery(`SELECT id, password_hash FROM admins WHERE email`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "password_hash"}).AddRow(1, string(hashed)))

	r := newTestEngine(t)
	h := NewAuthHandler(db, &mockSessionStore{})
	r.POST("/login", h.Login)

	req := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader("email=u@e.com&password=wrong"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Invalid email or password")
}

func TestAuth_Login_SessionStoreError_Returns500(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	hashed, _ := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	mock.ExpectQuery(`SELECT id, password_hash FROM admins WHERE email`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "password_hash"}).AddRow(1, string(hashed)))

	store := &mockSessionStore{
		setSession: func(context.Context, string, map[string]interface{}, time.Duration) error {
			return errors.New("redis down")
		},
	}
	r := newTestEngine(t)
	h := NewAuthHandler(db, store)
	r.POST("/login", h.Login)

	req := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader("email=u@e.com&password=pw"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Failed to create session")
}

func TestAuth_Logout_DeletesSessionAndRedirects(t *testing.T) {
	store := &mockSessionStore{}
	r := newTestEngine(t)
	h := NewAuthHandler(nil, store)
	r.POST("/logout", h.Logout)

	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "abc123"})
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/login", w.Header().Get("Location"))
	assert.Equal(t, []string{"abc123"}, store.deletedIDs)
	// Cookie is cleared (MaxAge -1).
	assert.Contains(t, w.Header().Get("Set-Cookie"), "session_id=;")
}

func TestAuth_Logout_NoCookie_StillRedirects(t *testing.T) {
	store := &mockSessionStore{}
	r := newTestEngine(t)
	h := NewAuthHandler(nil, store)
	r.POST("/logout", h.Logout)

	w := performRequest(r, httptest.NewRequest(http.MethodPost, "/logout", nil))

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/login", w.Header().Get("Location"))
	assert.Empty(t, store.deletedIDs, "no session ID to delete when cookie absent")
}

