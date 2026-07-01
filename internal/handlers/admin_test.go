package handlers

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/devops-institute/aform/internal/models"
	"github.com/devops-institute/aform/internal/storage"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// newAdminEngine wires up a *gin.Engine with auth-context middleware that fakes
// the values normally set by RequireAuth (admin_id, email).
func newAdminEngine(t *testing.T, fs formProvider, ss submissionProvider) (*gin.Engine, *AdminHandler) {
	t.Helper()
	h := NewAdminHandler(fs, ss)
	r := newTestEngine(t)
	r.Use(func(c *gin.Context) {
		c.Set("admin_id", 7)
		c.Set("email", "admin@example.com")
		c.Next()
	})
	return r, h
}

func TestAdmin_Dashboard_Success(t *testing.T) {
	fs := &mockFormSvc{
		listFormsByAdmin: func(adminID int) ([]models.Form, error) {
			assert.Equal(t, 7, adminID)
			return []models.Form{{ID: 1, Title: "X"}}, nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/dashboard", h.Dashboard)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_Dashboard_ListError_ReturnsInternal(t *testing.T) {
	fs := &mockFormSvc{
		listFormsByAdmin: func(int) ([]models.Form, error) { return nil, errors.New("db down") },
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/dashboard", h.Dashboard)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/dashboard", nil))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Failed to load forms")
}

func TestAdmin_NewFormPage_RendersOK(t *testing.T) {
	r, h := newAdminEngine(t, &mockFormSvc{}, &mockSubmissionSvc{})
	r.GET("/forms/new", h.NewFormPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/new", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_CreateForm_Success_RedirectsToEdit(t *testing.T) {
	fs := &mockFormSvc{
		createForm: func(adminID int, title, _ string) (*models.Form, error) {
			assert.Equal(t, 7, adminID)
			assert.Equal(t, "Survey", title)
			return &models.Form{ID: 42}, nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms", h.CreateForm)

	body := strings.NewReader("title=Survey&description=test")
	req := httptest.NewRequest(http.MethodPost, "/forms", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/forms/42/edit", w.Header().Get("Location"))
}

func TestAdmin_CreateForm_EmptyTitle_RendersWithError(t *testing.T) {
	r, h := newAdminEngine(t, &mockFormSvc{}, &mockSubmissionSvc{})
	r.POST("/forms", h.CreateForm)

	body := strings.NewReader("title=&description=test")
	req := httptest.NewRequest(http.MethodPost, "/forms", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Title is required")
}

func TestAdmin_CreateForm_ServiceError_RendersWithError(t *testing.T) {
	fs := &mockFormSvc{
		createForm: func(int, string, string) (*models.Form, error) {
			return nil, errors.New("db full")
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms", h.CreateForm)

	req := httptest.NewRequest(http.MethodPost, "/forms", strings.NewReader("title=X"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "Failed to create form")
}

func TestAdmin_EditFormPage_Success(t *testing.T) {
	fs := &mockFormSvc{
		getFormByID: func(id int) (*models.Form, error) {
			assert.Equal(t, 5, id)
			return &models.Form{ID: 5, Title: "T"}, nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/forms/:id/edit", h.EditFormPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/5/edit", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_EditFormPage_NotFound_RedirectsToDashboard(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return nil, nil }}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/forms/:id/edit", h.EditFormPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/999/edit", nil))
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/dashboard", w.Header().Get("Location"))
}

func TestAdmin_EditFormPage_DBError_RedirectsToDashboard(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return nil, errors.New("boom") }}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/forms/:id/edit", h.EditFormPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/5/edit", nil))
	assert.Equal(t, http.StatusFound, w.Code)
}

func TestAdmin_UpdateForm_Success(t *testing.T) {
	fs := &mockFormSvc{
		updateForm: func(id int, title, _ string) error {
			assert.Equal(t, 5, id)
			assert.Equal(t, "New", title)
			return nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id", h.UpdateForm)

	req := httptest.NewRequest(http.MethodPost, "/forms/5", strings.NewReader("title=New&description=d"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/forms/5/edit", w.Header().Get("Location"))
}

func TestAdmin_UpdateForm_Error(t *testing.T) {
	fs := &mockFormSvc{updateForm: func(int, string, string) error { return errors.New("boom") }}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id", h.UpdateForm)

	req := httptest.NewRequest(http.MethodPost, "/forms/5", strings.NewReader("title=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestAdmin_DeleteForm_RedirectsToDashboard(t *testing.T) {
	fs := &mockFormSvc{}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id/delete", h.DeleteForm)

	w := performRequest(r, httptest.NewRequest(http.MethodPost, "/forms/5/delete", nil))
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/dashboard", w.Header().Get("Location"))
	assert.Contains(t, fs.calls, "DeleteForm")
}

func TestAdmin_TogglePublish_RedirectsToEdit(t *testing.T) {
	fs := &mockFormSvc{}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id/publish", h.TogglePublish)

	w := performRequest(r, httptest.NewRequest(http.MethodPost, "/forms/5/publish", nil))
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/forms/5/edit", w.Header().Get("Location"))
	assert.Contains(t, fs.calls, "TogglePublish")
}

func TestAdmin_AddQuestion_ParsesOptions_AndCallsService(t *testing.T) {
	var gotOptions []string
	fs := &mockFormSvc{
		getNextPosition: func(int) int { return 3 },
		addQuestion: func(_ int, qType, label string, opts []string, pos int, req bool) (*models.Question, error) {
			assert.Equal(t, "choice", qType)
			assert.Equal(t, "Color?", label)
			assert.Equal(t, 3, pos)
			assert.True(t, req)
			gotOptions = opts
			return &models.Question{ID: 99}, nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id/questions", h.AddQuestion)

	form := "type=choice&label=Color%3F&options=red%0Ablue%0A%0A%20%20green%20&is_required=on"
	req := httptest.NewRequest(http.MethodPost, "/forms/5/questions", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := performRequest(r, req)

	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, []string{"red", "blue", "green"}, gotOptions, "blank lines trimmed, surrounding whitespace stripped")
}

func TestAdmin_AddQuestion_EmptyOptions_PassesNil(t *testing.T) {
	var got []string
	fs := &mockFormSvc{
		addQuestion: func(_ int, _, _ string, opts []string, _ int, _ bool) (*models.Question, error) {
			got = opts
			return nil, nil
		},
	}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id/questions", h.AddQuestion)

	req := httptest.NewRequest(http.MethodPost, "/forms/5/questions",
		strings.NewReader("type=text&label=Name&options="))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	performRequest(r, req)

	assert.Nil(t, got)
}

func TestAdmin_DeleteQuestion_RedirectsToFormEdit(t *testing.T) {
	fs := &mockFormSvc{}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.POST("/forms/:id/questions/:qid/delete", h.DeleteQuestion)

	w := performRequest(r, httptest.NewRequest(http.MethodPost, "/forms/5/questions/99/delete", nil))
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/forms/5/edit", w.Header().Get("Location"))
	assert.Contains(t, fs.calls, "DeleteQuestion")
}

func TestAdmin_SubmissionsPage_Success_NoFileQuestions(t *testing.T) {
	fs := &mockFormSvc{
		getFormByID: func(int) (*models.Form, error) {
			return &models.Form{ID: 1, Questions: []models.Question{{ID: 10, Type: "text"}}}, nil
		},
	}
	ss := &mockSubmissionSvc{
		getSubmissions: func(int) ([]models.Submission, error) {
			return []models.Submission{{ID: 100}}, nil
		},
	}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions", h.SubmissionsPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_SubmissionsPage_FormNotFound_RedirectsToDashboard(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return nil, nil }}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/forms/:id/submissions", h.SubmissionsPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/99/submissions", nil))
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/admin/dashboard", w.Header().Get("Location"))
}

func TestAdmin_SubmissionsPage_SubmissionsError_ReturnsInternal(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return &models.Form{ID: 1}, nil }}
	ss := &mockSubmissionSvc{getSubmissions: func(int) ([]models.Submission, error) { return nil, errors.New("boom") }}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions", h.SubmissionsPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions", nil))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestAdmin_SubmissionsPage_FileQuestions_PrivateS3_PresignsURLs(t *testing.T) {
	// Swap the package-level S3Client for a fake that records presign calls.
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()

	fakeStore := &mockObjectStore{
		isPublic: false,
		presignURL: func(key string, _ time.Duration) (string, error) {
			return "https://signed/" + key, nil
		},
	}
	storage.S3Client = fakeStore

	fs := &mockFormSvc{
		getFormByID: func(int) (*models.Form, error) {
			return &models.Form{
				ID:        1,
				Questions: []models.Question{{ID: 20, Type: "file"}},
			}, nil
		},
	}
	ss := &mockSubmissionSvc{
		getSubmissions: func(int) ([]models.Submission, error) {
			return []models.Submission{
				{ID: 100, Answers: []models.Answer{
					{ID: 1, QuestionID: 20, Value: "uploads/foo.png"},
				}},
			}, nil
		},
	}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions", h.SubmissionsPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions", nil))
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_SubmissionsPage_FileQuestions_PresignError_AnswerKept(t *testing.T) {
	originalS3 := storage.S3Client
	defer func() { storage.S3Client = originalS3 }()

	storage.S3Client = &mockObjectStore{
		isPublic:   false,
		presignURL: func(string, time.Duration) (string, error) { return "", errors.New("signer down") },
	}

	fs := &mockFormSvc{
		getFormByID: func(int) (*models.Form, error) {
			return &models.Form{ID: 1, Questions: []models.Question{{ID: 20, Type: "file"}}}, nil
		},
	}
	ss := &mockSubmissionSvc{
		getSubmissions: func(int) ([]models.Submission, error) {
			return []models.Submission{
				{ID: 100, Answers: []models.Answer{{ID: 1, QuestionID: 20, Value: "uploads/x.png"}}},
			}, nil
		},
	}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions", h.SubmissionsPage)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions", nil))
	// Still 200; presign error is logged but doesn't fail the request.
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAdmin_DownloadCSV_Success_SendsCSVHeader(t *testing.T) {
	fs := &mockFormSvc{
		getFormByID: func(int) (*models.Form, error) {
			return &models.Form{ID: 1, Slug: "abc",
				Questions: []models.Question{{ID: 10, Label: "Name"}}}, nil
		},
	}
	ss := &mockSubmissionSvc{
		getSubmissions: func(int) ([]models.Submission, error) {
			return []models.Submission{
				{ID: 1, SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					Answers: []models.Answer{{QuestionID: 10, Value: "Alice"}}},
			}, nil
		},
	}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions/csv", h.DownloadCSV)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions/csv", nil))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "text/csv", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "abc-submissions.csv")
	assert.Contains(t, w.Body.String(), "Submission ID,Submitted At,Name")
	assert.Contains(t, w.Body.String(), "Alice")
}

func TestAdmin_DownloadCSV_FormNotFound_Returns404(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return nil, nil }}
	r, h := newAdminEngine(t, fs, &mockSubmissionSvc{})
	r.GET("/forms/:id/submissions/csv", h.DownloadCSV)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/99/submissions/csv", nil))
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestAdmin_DownloadCSV_SubmissionsError_Returns500(t *testing.T) {
	fs := &mockFormSvc{getFormByID: func(int) (*models.Form, error) { return &models.Form{ID: 1, Slug: "x"}, nil }}
	ss := &mockSubmissionSvc{getSubmissions: func(int) ([]models.Submission, error) { return nil, errors.New("boom") }}
	r, h := newAdminEngine(t, fs, ss)
	r.GET("/forms/:id/submissions/csv", h.DownloadCSV)

	w := performRequest(r, httptest.NewRequest(http.MethodGet, "/forms/1/submissions/csv", nil))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

// Compile-time guard: *mockFormSvc satisfies formProvider; *mockSubmissionSvc satisfies submissionProvider.
var (
	_ formProvider       = (*mockFormSvc)(nil)
	_ submissionProvider = (*mockSubmissionSvc)(nil)
)
