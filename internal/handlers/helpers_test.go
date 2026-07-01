package handlers

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/devops-institute/aform/internal/models"
	"github.com/gin-gonic/gin"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// fakeTemplates registers minimal HTML templates so c.HTML(...) calls succeed.
// Each template renders just the Error field so tests can assert error messages.
const fakeTemplateSrc = `
{{define "dashboard.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "form_new.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "form_edit.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "submissions.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "login.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "form.html"}}{{if .Error}}ERROR:{{.Error}}{{end}}{{end}}
{{define "thankyou.html"}}OK{{end}}
`

// newTestEngine returns a gin.Engine with fake templates registered.
func newTestEngine(t *testing.T) *gin.Engine {
	t.Helper()
	r := gin.New()
	tmpl := template.Must(template.New("").Parse(fakeTemplateSrc))
	r.SetHTMLTemplate(tmpl)
	return r
}

// performRequest builds and runs a request against the engine, returning the recorder.
func performRequest(r http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// --- Mock formProvider ---

type mockFormSvc struct {
	createForm       func(adminID int, title, description string) (*models.Form, error)
	getFormByID      func(id int) (*models.Form, error)
	getFormBySlug    func(slug string) (*models.Form, error)
	listFormsByAdmin func(adminID int) ([]models.Form, error)
	updateForm       func(id int, title, description string) error
	deleteForm       func(id int) error
	togglePublish    func(id int) error
	addQuestion      func(formID int, qType, label string, options []string, position int, isRequired bool) (*models.Question, error)
	deleteQuestion   func(questionID int) error
	getNextPosition  func(formID int) int

	calls []string
}

func (m *mockFormSvc) record(op string) { m.calls = append(m.calls, op) }

func (m *mockFormSvc) CreateForm(adminID int, title, description string) (*models.Form, error) {
	m.record("CreateForm")
	if m.createForm != nil {
		return m.createForm(adminID, title, description)
	}
	return nil, errors.New("CreateForm not stubbed")
}

func (m *mockFormSvc) GetFormByID(id int) (*models.Form, error) {
	m.record("GetFormByID")
	if m.getFormByID != nil {
		return m.getFormByID(id)
	}
	return nil, nil
}

func (m *mockFormSvc) GetFormBySlug(slug string) (*models.Form, error) {
	m.record("GetFormBySlug")
	if m.getFormBySlug != nil {
		return m.getFormBySlug(slug)
	}
	return nil, nil
}

func (m *mockFormSvc) ListFormsByAdmin(adminID int) ([]models.Form, error) {
	m.record("ListFormsByAdmin")
	if m.listFormsByAdmin != nil {
		return m.listFormsByAdmin(adminID)
	}
	return nil, nil
}

func (m *mockFormSvc) UpdateForm(id int, title, description string) error {
	m.record("UpdateForm")
	if m.updateForm != nil {
		return m.updateForm(id, title, description)
	}
	return nil
}

func (m *mockFormSvc) DeleteForm(id int) error {
	m.record("DeleteForm")
	if m.deleteForm != nil {
		return m.deleteForm(id)
	}
	return nil
}

func (m *mockFormSvc) TogglePublish(id int) error {
	m.record("TogglePublish")
	if m.togglePublish != nil {
		return m.togglePublish(id)
	}
	return nil
}

func (m *mockFormSvc) AddQuestion(formID int, qType, label string, options []string, position int, isRequired bool) (*models.Question, error) {
	m.record("AddQuestion")
	if m.addQuestion != nil {
		return m.addQuestion(formID, qType, label, options, position, isRequired)
	}
	return nil, nil
}

func (m *mockFormSvc) DeleteQuestion(questionID int) error {
	m.record("DeleteQuestion")
	if m.deleteQuestion != nil {
		return m.deleteQuestion(questionID)
	}
	return nil
}

func (m *mockFormSvc) GetNextPosition(formID int) int {
	m.record("GetNextPosition")
	if m.getNextPosition != nil {
		return m.getNextPosition(formID)
	}
	return 1
}

// --- Mock submissionProvider ---

type mockSubmissionSvc struct {
	getSubmissions func(formID int) ([]models.Submission, error)
}

func (m *mockSubmissionSvc) GetSubmissions(formID int) ([]models.Submission, error) {
	if m.getSubmissions != nil {
		return m.getSubmissions(formID)
	}
	return nil, nil
}

// --- Mock cache.SessionStore ---

type mockSessionStore struct {
	setSession    func(ctx context.Context, id string, data map[string]interface{}, ttl time.Duration) error
	getSession    func(ctx context.Context, id string) (map[string]interface{}, error)
	deleteSession func(ctx context.Context, id string) error

	deletedIDs []string
}

func (m *mockSessionStore) SetSession(ctx context.Context, id string, data map[string]interface{}, ttl time.Duration) error {
	if m.setSession != nil {
		return m.setSession(ctx, id, data, ttl)
	}
	return nil
}

func (m *mockSessionStore) GetSession(ctx context.Context, id string) (map[string]interface{}, error) {
	if m.getSession != nil {
		return m.getSession(ctx, id)
	}
	return nil, nil
}

func (m *mockSessionStore) DeleteSession(ctx context.Context, id string) error {
	m.deletedIDs = append(m.deletedIDs, id)
	if m.deleteSession != nil {
		return m.deleteSession(ctx, id)
	}
	return nil
}

// --- Mock queue.Publisher ---

type mockPublisher struct {
	publish    func(body []byte) error
	closed     bool
	publishedN int
	lastBody   []byte
}

func (m *mockPublisher) Publish(body []byte) error {
	m.publishedN++
	m.lastBody = body
	if m.publish != nil {
		return m.publish(body)
	}
	return nil
}

func (m *mockPublisher) Close() { m.closed = true }

// --- Mock storage.ObjectStore ---

type mockObjectStore struct {
	upload     func(data []byte, key string, contentType string) (string, error)
	presignURL func(key string, expiry time.Duration) (string, error)
	isPublic   bool

	uploadedKey   string
	uploadedBytes int
}

func (m *mockObjectStore) Upload(data []byte, key string, contentType string) (string, error) {
	m.uploadedKey = key
	m.uploadedBytes = len(data)
	if m.upload != nil {
		return m.upload(data, key, contentType)
	}
	return "https://example/" + key, nil
}

func (m *mockObjectStore) PresignURL(key string, expiry time.Duration) (string, error) {
	if m.presignURL != nil {
		return m.presignURL(key, expiry)
	}
	return "https://signed/" + key, nil
}

func (m *mockObjectStore) IsPublic() bool { return m.isPublic }
