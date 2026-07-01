package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-redis/redismock/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestStore wraps redismock with a *RedisStore. Tests interact with the
// real go-redis client API while the connection is a fake.
func newTestStore(t *testing.T) (*RedisStore, redismock.ClientMock) {
	t.Helper()
	client, mock := redismock.NewClientMock()
	return &RedisStore{client: client}, mock
}

func TestRedisStore_SetSession_Success(t *testing.T) {
	store, mock := newTestStore(t)
	data := map[string]interface{}{"user_id": float64(7), "role": "admin"}
	// json.Marshal produces deterministic output for our shape.
	mock.ExpectSet("session:abc", []byte(`{"role":"admin","user_id":7}`), 5*time.Minute).SetVal("OK")

	require.NoError(t, store.SetSession(context.Background(), "abc", data, 5*time.Minute))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRedisStore_SetSession_RedisError_Propagates(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectSet("session:x", []byte(`{}`), time.Minute).SetErr(errors.New("oom"))

	err := store.SetSession(context.Background(), "x", map[string]interface{}{}, time.Minute)
	require.Error(t, err)
}

func TestRedisStore_SetSession_MarshalError(t *testing.T) {
	// A channel value isn't JSON-marshalable — drives the marshal-error branch.
	store, _ := newTestStore(t)
	bad := map[string]interface{}{"ch": make(chan int)}

	err := store.SetSession(context.Background(), "x", bad, time.Minute)
	require.Error(t, err)
}

func TestRedisStore_GetSession_Found(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectGet("session:abc").SetVal(`{"user_id":7,"role":"admin"}`)

	got, err := store.GetSession(context.Background(), "abc")
	require.NoError(t, err)
	assert.Equal(t, float64(7), got["user_id"])
	assert.Equal(t, "admin", got["role"])
}

func TestRedisStore_GetSession_NotFound_ReturnsNilNil(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectGet("session:missing").RedisNil()

	got, err := store.GetSession(context.Background(), "missing")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestRedisStore_GetSession_RedisError(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectGet("session:x").SetErr(errors.New("network"))

	_, err := store.GetSession(context.Background(), "x")
	require.Error(t, err)
}

func TestRedisStore_GetSession_MalformedJSON(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectGet("session:x").SetVal(`not-json`)

	_, err := store.GetSession(context.Background(), "x")
	require.Error(t, err)
}

func TestRedisStore_DeleteSession_Success(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectDel("session:abc").SetVal(1)

	require.NoError(t, store.DeleteSession(context.Background(), "abc"))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestRedisStore_DeleteSession_Error(t *testing.T) {
	store, mock := newTestStore(t)
	mock.ExpectDel("session:abc").SetErr(errors.New("network"))

	err := store.DeleteSession(context.Background(), "abc")
	require.Error(t, err)
}

// Compile-time guard that *RedisStore satisfies SessionStore.
var _ SessionStore = (*RedisStore)(nil)
