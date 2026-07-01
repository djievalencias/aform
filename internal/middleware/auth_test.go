package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// stubSessionStore is a hand-rolled mock for cache.SessionStore.
type stubSessionStore struct {
	get func(ctx context.Context, id string) (map[string]interface{}, error)
}

func (s *stubSessionStore) SetSession(_ context.Context, _ string, _ map[string]interface{}, _ time.Duration) error {
	return nil
}

func (s *stubSessionStore) GetSession(ctx context.Context, id string) (map[string]interface{}, error) {
	if s.get != nil {
		return s.get(ctx, id)
	}
	return nil, nil
}

func (s *stubSessionStore) DeleteSession(_ context.Context, _ string) error { return nil }

func newProtectedRouter(store *stubSessionStore) *gin.Engine {
	r := gin.New()
	r.GET("/protected", RequireAuth(store), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"admin_id": c.GetInt("admin_id"),
			"email":    c.GetString("email"),
		})
	})
	return r
}

func TestRequireAuth_NoCookie_RedirectsToLogin(t *testing.T) {
	r := newProtectedRouter(&stubSessionStore{})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/login", w.Header().Get("Location"))
}

func TestRequireAuth_EmptyCookie_RedirectsToLogin(t *testing.T) {
	r := newProtectedRouter(&stubSessionStore{})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: ""})
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
}

func TestRequireAuth_SessionStoreError_RedirectsToLogin(t *testing.T) {
	store := &stubSessionStore{
		get: func(context.Context, string) (map[string]interface{}, error) {
			return nil, errors.New("redis down")
		},
	}
	r := newProtectedRouter(store)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "valid-looking"})
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/login", w.Header().Get("Location"))
}

func TestRequireAuth_NilSession_RedirectsToLogin(t *testing.T) {
	store := &stubSessionStore{
		get: func(context.Context, string) (map[string]interface{}, error) { return nil, nil },
	}
	r := newProtectedRouter(store)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "expired"})
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusFound, w.Code)
}

func TestRequireAuth_Valid_PopulatesContext(t *testing.T) {
	store := &stubSessionStore{
		get: func(context.Context, string) (map[string]interface{}, error) {
			return map[string]interface{}{"admin_id": float64(7), "email": "admin@example.com"}, nil
		},
	}
	r := newProtectedRouter(store)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "valid"})
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"admin_id":7`)
	assert.Contains(t, w.Body.String(), `"email":"admin@example.com"`)
}

func TestRequireAuth_Valid_MissingFields_StillPasses(t *testing.T) {
	// Session present but without admin_id/email — handler still runs (no required field check).
	store := &stubSessionStore{
		get: func(context.Context, string) (map[string]interface{}, error) {
			return map[string]interface{}{"unrelated": "value"}, nil
		},
	}
	r := newProtectedRouter(store)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "valid"})
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}
