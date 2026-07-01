package services

import (
	"bytes"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/devops-institute/aform/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportCSV_EmptySubmissions_WritesHeaderOnly(t *testing.T) {
	var buf bytes.Buffer
	qs := []models.Question{
		{ID: 1, Label: "Name"},
		{ID: 2, Label: "Age"},
	}

	require.NoError(t, ExportCSV(&buf, qs, nil))

	rows := parseCSV(t, &buf)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{"Submission ID", "Submitted At", "Name", "Age"}, rows[0])
}

func TestExportCSV_SingleSubmission(t *testing.T) {
	var buf bytes.Buffer
	qs := []models.Question{
		{ID: 1, Label: "Name"},
		{ID: 2, Label: "Age"},
	}
	subs := []models.Submission{
		{
			ID:          7,
			SubmittedAt: time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC),
			Answers: []models.Answer{
				{QuestionID: 1, Value: "Alice"},
				{QuestionID: 2, Value: "30"},
			},
		},
	}

	require.NoError(t, ExportCSV(&buf, qs, subs))

	rows := parseCSV(t, &buf)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"7", "2026-01-02 15:04:05", "Alice", "30"}, rows[1])
}

func TestExportCSV_AnswersMatchQuestionsByID_NotOrder(t *testing.T) {
	// Even if answers come in mixed order, they should align to the right column.
	var buf bytes.Buffer
	qs := []models.Question{
		{ID: 10, Label: "Q10"},
		{ID: 20, Label: "Q20"},
		{ID: 30, Label: "Q30"},
	}
	subs := []models.Submission{
		{
			ID:          1,
			SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Answers: []models.Answer{
				{QuestionID: 30, Value: "third"},
				{QuestionID: 10, Value: "first"},
				{QuestionID: 20, Value: "second"},
			},
		},
	}

	require.NoError(t, ExportCSV(&buf, qs, subs))

	rows := parseCSV(t, &buf)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"1", "2026-01-01 00:00:00", "first", "second", "third"}, rows[1])
}

func TestExportCSV_AnswerForUnknownQuestion_Skipped(t *testing.T) {
	var buf bytes.Buffer
	qs := []models.Question{{ID: 1, Label: "Name"}}
	subs := []models.Submission{
		{
			ID:          1,
			SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Answers: []models.Answer{
				{QuestionID: 1, Value: "Alice"},
				{QuestionID: 999, Value: "orphan"},
			},
		},
	}

	require.NoError(t, ExportCSV(&buf, qs, subs))

	rows := parseCSV(t, &buf)
	require.Len(t, rows, 2)
	assert.Equal(t, []string{"1", "2026-01-01 00:00:00", "Alice"}, rows[1])
	assert.NotContains(t, buf.String(), "orphan")
}

func TestExportCSV_SpecialCharacters_AreQuoted(t *testing.T) {
	var buf bytes.Buffer
	qs := []models.Question{{ID: 1, Label: "Comment"}}
	subs := []models.Submission{
		{
			ID:          1,
			SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Answers: []models.Answer{
				{QuestionID: 1, Value: `line1
line2,with,commas and "quotes"`},
			},
		},
	}

	require.NoError(t, ExportCSV(&buf, qs, subs))

	rows := parseCSV(t, &buf)
	require.Len(t, rows, 2)
	assert.Contains(t, rows[1][2], "line1")
	assert.Contains(t, rows[1][2], `"quotes"`)
}

func TestExportCSV_WriterError_PropagatesOnHeader(t *testing.T) {
	// csv.Writer is buffered (default 4096B), so a small header won't actually
	// reach the underlying writer. Build a huge header to force a flush during Write.
	w := &failingWriter{failAfter: 0}
	qs := make([]models.Question, 200)
	for i := range qs {
		qs[i] = models.Question{ID: i + 1, Label: strings.Repeat("L", 50)}
	}
	err := ExportCSV(w, qs, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "header")
}

func TestExportCSV_WriterError_PropagatesOnRow(t *testing.T) {
	// Allow header through, fail on data row. Need a row big enough to trigger
	// a flush against the buffered csv.Writer.
	w := &failingWriter{failAfter: 200}
	qs := []models.Question{{ID: 1, Label: "Name"}}
	subs := []models.Submission{
		{
			ID:          1,
			SubmittedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Answers:     []models.Answer{{QuestionID: 1, Value: strings.Repeat("x", 5000)}},
		},
	}
	err := ExportCSV(w, qs, subs)
	require.Error(t, err)
}

// parseCSV decodes the bytes written so far into rows for assertion.
func parseCSV(t *testing.T, buf *bytes.Buffer) [][]string {
	t.Helper()
	rows, err := csv.NewReader(buf).ReadAll()
	require.NoError(t, err)
	return rows
}

// failingWriter returns an error once total written bytes exceed failAfter.
type failingWriter struct {
	written   int
	failAfter int
}

func (f *failingWriter) Write(p []byte) (int, error) {
	f.written += len(p)
	if f.written > f.failAfter {
		return 0, errors.New("simulated write failure")
	}
	return len(p), nil
}
