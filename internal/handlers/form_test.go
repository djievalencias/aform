package handlers

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/devops-institute/aform/internal/models"
	"github.com/devops-institute/aform/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForm_ShowForm_Found(t *testing.T) {
	fs := &mockFormSvc{
		getFormBySlug: func(slug string) (*models.Form, error) {
			assert.Equal(t, "abc", slug)
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.GET("/f/:slug", h.ShowForm)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/f/abc", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestForm_ShowForm_Unpublished_Returns404(t *testing.T) {
	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, IsPublished: false}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.GET("/f/:slug", h.ShowForm)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/f/abc", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "Form not found")
}

func TestForm_ShowForm_NotFound_Returns404(t *testing.T) {
	fs := &mockFormSvc{getFormBySlug: func(string) (*models.Form, error) { return nil, nil }}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.GET("/f/:slug", h.ShowForm)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/f/missing", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestForm_ShowForm_DBError_Returns404(t *testing.T) {
	fs := &mockFormSvc{getFormBySlug: func(string) (*models.Form, error) { return nil, errors.New("boom") }}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.GET("/f/:slug", h.ShowForm)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/f/x", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestForm_ThankYou_RendersOK(t *testing.T) {
	r := newTestEngine(t)
	h := NewFormHandler(&mockFormSvc{}, &mockPublisher{})
	r.GET("/f/:slug/thank-you", h.ThankYou)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/f/abc/thank-you", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestForm_SubmitForm_TextAndCheckbox_PublishesPayload(t *testing.T) {
	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{
				ID:          1,
				Slug:        "abc",
				IsPublished: true,
				Questions: []models.Question{
					{ID: 10, Type: "text", Label: "Name"},
					{ID: 11, Type: "checkbox", Label: "Likes"},
					{ID: 12, Type: "text", Label: "Unfilled"},
				},
			}, nil
		},
	}
	pub := &mockPublisher{}
	r := newTestEngine(t)
	h := NewFormHandler(fs, pub)
	r.POST("/f/:slug", h.SubmitForm)

	body := strings.NewReader("q_10=Alice&q_11=red&q_11=blue&q_12=")
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/f/abc/thank-you", w.Header().Get("Location"))
	require.Equal(t, 1, pub.publishedN)
	// Decoded payload should contain Alice + JSON-encoded checkbox.
	bodyStr := string(pub.lastBody)
	assert.Contains(t, bodyStr, `"form_id":1`)
	assert.Contains(t, bodyStr, `"10":"Alice"`)
	// Checkbox value is JSON-marshaled to a string before being stored, so the
	// final payload double-encodes it.
	assert.Contains(t, bodyStr, `[\"red\",\"blue\"]`)
	assert.NotContains(t, bodyStr, `"12"`, "empty text fields are skipped")
}

func TestForm_SubmitForm_UnpublishedForm_Returns404(t *testing.T) {
	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, IsPublished: false}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.POST("/f/:slug", h.SubmitForm)

	w := performRequest(r, httptest.NewRequest(http.MethodPost, "/f/abc", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestForm_SubmitForm_PublishError_Returns500(t *testing.T) {
	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{{ID: 10, Type: "text"}}}, nil
		},
	}
	pub := &mockPublisher{publish: func([]byte) error { return errors.New("broker gone") }}
	r := newTestEngine(t)
	h := NewFormHandler(fs, pub)
	r.POST("/f/:slug", h.SubmitForm)

	req := httptest.NewRequest(http.MethodPost, "/f/abc", strings.NewReader("q_10=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Failed to submit")
}

func TestForm_SubmitForm_FileUpload_S3NotConfigured_Returns503(t *testing.T) {
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()
	storage.S3Client = nil

	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{{ID: 20, Type: "file", Label: "Pic"}}}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.POST("/f/:slug", h.SubmitForm)

	body, ct := buildMultipart(t, "q_20", "photo.png", "image/png", smallPNG(t))
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", ct)
	w := performRequest(r, req)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Contains(t, w.Body.String(), "not configured")
}

func TestForm_SubmitForm_FileUpload_BadContentType_Returns400(t *testing.T) {
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()
	storage.S3Client = &mockObjectStore{}

	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{{ID: 20, Type: "file", Label: "Pic"}}}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.POST("/f/:slug", h.SubmitForm)

	body, ct := buildMultipart(t, "q_20", "evil.exe", "application/octet-stream", []byte("MZ\x90\x00"))
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", ct)
	w := performRequest(r, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "Only image files are allowed")
}

func TestForm_SubmitForm_FileUpload_S3Error_Returns500(t *testing.T) {
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()
	storage.S3Client = &mockObjectStore{
		upload: func([]byte, string, string) (string, error) {
			return "", errors.New("403 access denied")
		},
	}

	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{{ID: 20, Type: "file", Label: "Pic"}}}, nil
		},
	}
	r := newTestEngine(t)
	h := NewFormHandler(fs, &mockPublisher{})
	r.POST("/f/:slug", h.SubmitForm)

	body, ct := buildMultipart(t, "q_20", "photo.png", "image/png", smallPNG(t))
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", ct)
	w := performRequest(r, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Failed to upload")
}

func TestForm_SubmitForm_FileUpload_Success_PassesPathToQueue(t *testing.T) {
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()
	fake := &mockObjectStore{}
	storage.S3Client = fake

	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{{ID: 20, Type: "file", Label: "Pic"}}}, nil
		},
	}
	pub := &mockPublisher{}
	r := newTestEngine(t)
	h := NewFormHandler(fs, pub)
	r.POST("/f/:slug", h.SubmitForm)

	body, ct := buildMultipart(t, "q_20", "photo.png", "image/png", smallPNG(t))
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", ct)
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, 1, pub.publishedN)
	assert.Contains(t, fake.uploadedKey, "forms/abc/q20/")
	assert.Contains(t, fake.uploadedKey, "photo.png")
	assert.Contains(t, string(pub.lastBody), "https://example/forms/abc/q20/")
}

func TestForm_SubmitForm_NoFileUploadedForFileQuestion_StillSubmits(t *testing.T) {
	// File question with no uploaded file → just skipped, submission still goes through.
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()
	storage.S3Client = &mockObjectStore{}

	fs := &mockFormSvc{
		getFormBySlug: func(string) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc", IsPublished: true,
				Questions: []models.Question{
					{ID: 20, Type: "file"},
					{ID: 21, Type: "text"},
				}}, nil
		},
	}
	pub := &mockPublisher{}
	r := newTestEngine(t)
	h := NewFormHandler(fs, pub)
	r.POST("/f/:slug", h.SubmitForm)

	// Send only the text field, no file part for q_20.
	body := strings.NewReader("q_21=hello")
	req := httptest.NewRequest(http.MethodPost, "/f/abc", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, 1, pub.publishedN)
	assert.NotContains(t, string(pub.lastBody), `"20"`)
	assert.Contains(t, string(pub.lastBody), `"21":"hello"`)
}

// --- helpers ---

func smallPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{200, 100, 50, 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// buildMultipart returns a multipart body + Content-Type header for a single-file upload.
func buildMultipart(t *testing.T, fieldName, filename, contentType string, body []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="`+fieldName+`"; filename="`+filename+`"`)
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	require.NoError(t, err)
	_, err = part.Write(body)
	require.NoError(t, err)
	require.NoError(t, w.Close())

	return &buf, w.FormDataContentType()
}
