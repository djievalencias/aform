package services

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/devops-institute/aform/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	submissionCols = []string{"id", "form_id", "submitted_at"}
	answerCols     = []string{"id", "submission_id", "question_id", "value"}
)

func newSubmissionFixture(t *testing.T) (*SubmissionService, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	require.NoError(t, err)
	return NewSubmissionService(db), mock, func() { _ = db.Close() }
}

func TestNewSubmissionService_ReturnsBoundInstance(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()

	s := NewSubmissionService(db)
	require.NotNil(t, s)
	assert.Same(t, db, s.db)
}

func TestSubmissionService_SaveSubmission_Success(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO submissions`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(100))
	mock.ExpectExec(`INSERT INTO answers`).
		WithArgs(100, 10, "Alice").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	payload := models.SubmissionPayload{
		FormID:  1,
		Answers: map[string]string{"10": "Alice"},
	}
	require.NoError(t, s.SaveSubmission(payload))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSubmissionService_SaveSubmission_BeginError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin().WillReturnError(errors.New("conn lost"))

	err := s.SaveSubmission(models.SubmissionPayload{FormID: 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "begin transaction")
}

func TestSubmissionService_SaveSubmission_InsertSubmissionError_RollsBack(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO submissions`).
		WillReturnError(errors.New("constraint violation"))
	mock.ExpectRollback()

	err := s.SaveSubmission(models.SubmissionPayload{FormID: 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insert submission")
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSubmissionService_SaveSubmission_InsertAnswerError_RollsBack(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO submissions`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(100))
	mock.ExpectExec(`INSERT INTO answers`).
		WillReturnError(errors.New("fk violation"))
	mock.ExpectRollback()

	err := s.SaveSubmission(models.SubmissionPayload{
		FormID:  1,
		Answers: map[string]string{"10": "Alice"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insert answer")
}

func TestSubmissionService_SaveSubmission_InvalidQuestionIDStr_Skipped(t *testing.T) {
	// Non-numeric keys should be silently skipped, not fail.
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO submissions`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(100))
	// Only the valid answer should be inserted.
	mock.ExpectExec(`INSERT INTO answers`).
		WithArgs(100, 10, "valid").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	require.NoError(t, s.SaveSubmission(models.SubmissionPayload{
		FormID:  1,
		Answers: map[string]string{"10": "valid", "not-a-number": "skipped"},
	}))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSubmissionService_SaveSubmission_CommitError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`INSERT INTO submissions`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(100))
	mock.ExpectCommit().WillReturnError(errors.New("commit failed"))

	err := s.SaveSubmission(models.SubmissionPayload{FormID: 1})
	require.Error(t, err)
}

func TestSubmissionService_GetSubmissions_Success_WithAnswers(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM submissions WHERE form_id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows(submissionCols).
			AddRow(100, 1, now).
			AddRow(101, 1, now))
	// Each submission gets a follow-up answers query.
	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WithArgs(100).
		WillReturnRows(sqlmock.NewRows(answerCols).
			AddRow(1, 100, 10, "Alice"))
	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WithArgs(101).
		WillReturnRows(sqlmock.NewRows(answerCols))

	subs, err := s.GetSubmissions(1)
	require.NoError(t, err)
	require.Len(t, subs, 2)
	assert.Len(t, subs[0].Answers, 1)
	assert.Equal(t, "Alice", subs[0].Answers[0].Value)
	assert.Empty(t, subs[1].Answers)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSubmissionService_GetSubmissions_QueryError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM submissions WHERE form_id`).
		WillReturnError(errors.New("db down"))

	_, err := s.GetSubmissions(1)
	require.Error(t, err)
}

func TestSubmissionService_GetSubmissions_ScanError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM submissions WHERE form_id`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1)) // wrong shape

	_, err := s.GetSubmissions(1)
	require.Error(t, err)
}

func TestSubmissionService_GetSubmissions_AnswersError_Propagates(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	now := time.Now()
	mock.ExpectQuery(`SELECT .* FROM submissions WHERE form_id`).
		WillReturnRows(sqlmock.NewRows(submissionCols).AddRow(100, 1, now))
	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WillReturnError(errors.New("answers boom"))

	_, err := s.GetSubmissions(1)
	require.Error(t, err)
}

func TestSubmissionService_GetAnswers_Success(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WithArgs(100).
		WillReturnRows(sqlmock.NewRows(answerCols).
			AddRow(1, 100, 10, "Alice").
			AddRow(2, 100, 11, "30"))

	ans, err := s.GetAnswers(100)
	require.NoError(t, err)
	require.Len(t, ans, 2)
	assert.Equal(t, "Alice", ans[0].Value)
}

func TestSubmissionService_GetAnswers_QueryError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WillReturnError(errors.New("boom"))

	_, err := s.GetAnswers(100)
	require.Error(t, err)
}

func TestSubmissionService_GetAnswers_ScanError(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT .* FROM answers WHERE submission_id`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))

	_, err := s.GetAnswers(100)
	require.Error(t, err)
}

func TestSubmissionService_CountSubmissions_Success(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM submissions WHERE form_id`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(42))

	count, err := s.CountSubmissions(1)
	require.NoError(t, err)
	assert.Equal(t, 42, count)
}

func TestSubmissionService_CountSubmissions_Error(t *testing.T) {
	s, mock, cleanup := newSubmissionFixture(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM submissions WHERE form_id`).
		WillReturnError(errors.New("boom"))

	_, err := s.CountSubmissions(1)
	require.Error(t, err)
}
