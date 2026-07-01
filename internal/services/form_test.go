package services

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// formCols / questionCols are the column orderings the production queries return.
var (
	formCols     = []string{"id", "admin_id", "title", "description", "slug", "is_published", "created_at", "updated_at"}
	questionCols = []string{"id", "form_id", "type", "label", "options", "position", "is_required"}
)

// newFormFixture spins up a sqlmock + FormService bound to it.
func newFormFixture(t *testing.T) (*FormService, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)
	return NewFormService(db), mock, func() { _ = db.Close() }
}

func TestNewFormService_ReturnsBoundInstance(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	s := NewFormService(db)
	require.NotNil(t, s)
	assert.Same(t, db, s.db)
}

func TestFormService_CreateForm_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`INSERT INTO forms`).
		WithArgs(sqlmock.AnyArg(), "Survey", "desc", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(formCols).
			AddRow(1, 7, "Survey", "desc", "abc123", false, now, now))

	got, err := s.CreateForm(7, "Survey", "desc")
	require.NoError(t, err)
	assert.Equal(t, 1, got.ID)
	assert.Equal(t, "Survey", got.Title)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestFormService_CreateForm_DBError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`INSERT INTO forms`).
		WillReturnError(errors.New("boom"))

	_, err := s.CreateForm(7, "T", "D")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create form")
}

func TestFormService_GetFormByID_Found(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM forms WHERE id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows(formCols).
			AddRow(1, 7, "Survey", "desc", "abc", true, now, now))
	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows(questionCols).
			AddRow(10, 1, "text", "Name", nil, 1, true))

	got, err := s.GetFormByID(1)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "Survey", got.Title)
	require.Len(t, got.Questions, 1)
	assert.Equal(t, "Name", got.Questions[0].Label)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestFormService_GetFormByID_NotFound_ReturnsNilNil(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM forms WHERE id`).
		WithArgs(999).
		WillReturnError(sql.ErrNoRows)

	got, err := s.GetFormByID(999)
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestFormService_GetFormByID_DBError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM forms WHERE id`).
		WillReturnError(errors.New("db down"))

	_, err := s.GetFormByID(1)
	require.Error(t, err)
}

func TestFormService_GetFormByID_QuestionsError_Propagates(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM forms WHERE id`).
		WillReturnRows(sqlmock.NewRows(formCols).
			AddRow(1, 7, "T", "D", "s", true, now, now))
	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WillReturnError(errors.New("questions failed"))

	_, err := s.GetFormByID(1)
	require.Error(t, err)
}

func TestFormService_GetFormBySlug_Found(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM forms WHERE slug`).
		WithArgs("abc").
		WillReturnRows(sqlmock.NewRows(formCols).
			AddRow(1, 7, "Survey", "desc", "abc", true, now, now))
	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WillReturnRows(sqlmock.NewRows(questionCols))

	got, err := s.GetFormBySlug("abc")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "abc", got.Slug)
}

func TestFormService_GetFormBySlug_NotFound(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM forms WHERE slug`).
		WillReturnError(sql.ErrNoRows)

	got, err := s.GetFormBySlug("missing")
	require.NoError(t, err)
	assert.Nil(t, got)
}

func TestFormService_GetFormBySlug_DBError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM forms WHERE slug`).
		WillReturnError(errors.New("db down"))

	_, err := s.GetFormBySlug("x")
	require.Error(t, err)
}

func TestFormService_ListFormsByAdmin_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM forms WHERE admin_id`).
		WithArgs(7).
		WillReturnRows(sqlmock.NewRows(formCols).
			AddRow(1, 7, "A", "", "a", false, now, now).
			AddRow(2, 7, "B", "", "b", true, now, now))

	forms, err := s.ListFormsByAdmin(7)
	require.NoError(t, err)
	assert.Len(t, forms, 2)
}

func TestFormService_ListFormsByAdmin_QueryError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM forms WHERE admin_id`).
		WillReturnError(errors.New("boom"))

	_, err := s.ListFormsByAdmin(7)
	require.Error(t, err)
}

func TestFormService_ListFormsByAdmin_ScanError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	// Wrong number of columns → scan fails.
	mock.ExpectQuery(`SELECT .* FROM forms WHERE admin_id`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	_, err := s.ListFormsByAdmin(7)
	require.Error(t, err)
}

func TestFormService_UpdateForm_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`UPDATE forms SET title`).
		WithArgs("new", "desc", 1).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, s.UpdateForm(1, "new", "desc"))
}

func TestFormService_UpdateForm_Error(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`UPDATE forms SET title`).
		WillReturnError(errors.New("nope"))

	require.Error(t, s.UpdateForm(1, "new", "desc"))
}

func TestFormService_DeleteForm_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`DELETE FROM forms WHERE id`).
		WithArgs(5).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, s.DeleteForm(5))
}

func TestFormService_DeleteForm_Error(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`DELETE FROM forms WHERE id`).
		WillReturnError(errors.New("fk violation"))

	require.Error(t, s.DeleteForm(5))
}

func TestFormService_TogglePublish_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`UPDATE forms SET is_published = NOT is_published`).
		WithArgs(3).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, s.TogglePublish(3))
}

func TestFormService_TogglePublish_Error(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`UPDATE forms SET is_published`).
		WillReturnError(errors.New("nope"))

	require.Error(t, s.TogglePublish(3))
}

func TestFormService_GetQuestions_Success_WithAndWithoutOptions(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	optsJSON := `["a","b"]`
	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows(questionCols).
			AddRow(10, 1, "text", "Name", nil, 1, true).
			AddRow(11, 1, "choice", "Color", optsJSON, 2, false))

	qs, err := s.GetQuestions(1)
	require.NoError(t, err)
	require.Len(t, qs, 2)
	assert.Nil(t, qs[0].Options)
	assert.JSONEq(t, optsJSON, string(qs[1].Options))
}

func TestFormService_GetQuestions_QueryError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WillReturnError(errors.New("boom"))

	_, err := s.GetQuestions(1)
	require.Error(t, err)
}

func TestFormService_GetQuestions_ScanError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM questions WHERE form_id`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1)) // wrong shape

	_, err := s.GetQuestions(1)
	require.Error(t, err)
}

func TestFormService_AddQuestion_WithOptions(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	optsJSON := `["yes","no"]`
	mock.ExpectQuery(`INSERT INTO questions`).
		WithArgs(1, "choice", "Approve?", optsJSON, 1, true).
		WillReturnRows(sqlmock.NewRows(questionCols).
			AddRow(50, 1, "choice", "Approve?", optsJSON, 1, true))

	q, err := s.AddQuestion(1, "choice", "Approve?", []string{"yes", "no"}, 1, true)
	require.NoError(t, err)
	assert.Equal(t, 50, q.ID)
	assert.JSONEq(t, optsJSON, string(q.Options))
}

func TestFormService_AddQuestion_WithoutOptions(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`INSERT INTO questions`).
		WithArgs(1, "text", "Name", nil, 1, false).
		WillReturnRows(sqlmock.NewRows(questionCols).
			AddRow(51, 1, "text", "Name", nil, 1, false))

	q, err := s.AddQuestion(1, "text", "Name", nil, 1, false)
	require.NoError(t, err)
	assert.Nil(t, q.Options)
}

func TestFormService_AddQuestion_InsertError(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`INSERT INTO questions`).
		WillReturnError(errors.New("constraint"))

	_, err := s.AddQuestion(1, "text", "Name", nil, 1, false)
	require.Error(t, err)
}

func TestFormService_DeleteQuestion_Success(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`DELETE FROM questions WHERE id`).
		WithArgs(50).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, s.DeleteQuestion(50))
}

func TestFormService_DeleteQuestion_Error(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectExec(`DELETE FROM questions WHERE id`).
		WillReturnError(errors.New("nope"))

	require.Error(t, s.DeleteQuestion(50))
}

func TestFormService_GetNextPosition_ReturnsScannedValue(t *testing.T) {
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT COALESCE\(MAX\(position\), 0\) \+ 1 FROM questions WHERE form_id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"pos"}).AddRow(5))

	assert.Equal(t, 5, s.GetNextPosition(1))
}

func TestFormService_GetNextPosition_OnQueryError_ReturnsZero(t *testing.T) {
	// Production code intentionally swallows the error and returns whatever pos
	// holds (zero value). Lock that behavior in.
	s, mock, cleanup := newFormFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT COALESCE`).
		WillReturnError(errors.New("boom"))

	assert.Equal(t, 0, s.GetNextPosition(1))
}

