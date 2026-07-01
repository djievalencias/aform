package models

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuestion_OptionsList(t *testing.T) {
	tests := []struct {
		name    string
		options json.RawMessage
		want    []string
	}{
		{name: "nil options returns nil", options: nil, want: nil},
		{name: "empty json array returns empty slice", options: json.RawMessage(`[]`), want: []string{}},
		{name: "single option", options: json.RawMessage(`["yes"]`), want: []string{"yes"}},
		{name: "multiple options", options: json.RawMessage(`["a","b","c"]`), want: []string{"a", "b", "c"}},
		{name: "malformed json returns nil", options: json.RawMessage(`{not json`), want: nil},
		{name: "wrong shape (object) returns nil", options: json.RawMessage(`{"k":"v"}`), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := &Question{Options: tt.options}
			got := q.OptionsList()
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestAdmin_JSONRoundTrip_HidesPasswordHash(t *testing.T) {
	a := Admin{
		ID:           7,
		Email:        "admin@example.com",
		PasswordHash: "should-not-appear",
		CreatedAt:    time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
	}
	b, err := json.Marshal(a)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "should-not-appear")
	assert.NotContains(t, string(b), "password_hash")
	assert.Contains(t, string(b), `"email":"admin@example.com"`)
}

func TestForm_JSONRoundTrip(t *testing.T) {
	original := Form{
		ID:          1,
		AdminID:     2,
		Title:       "Survey",
		Description: "test description",
		Slug:        "survey",
		IsPublished: true,
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt:   time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Questions: []Question{
			{ID: 10, FormID: 1, Type: "text", Label: "Name", Position: 1, IsRequired: true},
		},
	}
	b, err := json.Marshal(original)
	require.NoError(t, err)

	var got Form
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, original.Title, got.Title)
	assert.Equal(t, original.IsPublished, got.IsPublished)
	require.Len(t, got.Questions, 1)
	assert.Equal(t, "Name", got.Questions[0].Label)
}

func TestForm_OmitsEmptyQuestions(t *testing.T) {
	f := Form{ID: 1, Title: "no qs"}
	b, err := json.Marshal(f)
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"questions"`)
}

func TestQuestion_OmitsEmptyOptions(t *testing.T) {
	q := Question{ID: 1, Type: "text", Label: "Name"}
	b, err := json.Marshal(q)
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"options"`)
}

func TestSubmission_JSONRoundTrip(t *testing.T) {
	original := Submission{
		ID:          99,
		FormID:      1,
		SubmittedAt: time.Date(2026, 5, 11, 10, 30, 0, 0, time.UTC),
		Answers: []Answer{
			{ID: 1, SubmissionID: 99, QuestionID: 10, Value: "Alice"},
			{ID: 2, SubmissionID: 99, QuestionID: 11, Value: "30"},
		},
	}
	b, err := json.Marshal(original)
	require.NoError(t, err)

	var got Submission
	require.NoError(t, json.Unmarshal(b, &got))
	assert.Equal(t, original.ID, got.ID)
	require.Len(t, got.Answers, 2)
	assert.Equal(t, "Alice", got.Answers[0].Value)
}

func TestSubmissionPayload_JSONShape(t *testing.T) {
	p := SubmissionPayload{
		FormID:  42,
		Answers: map[string]string{"10": "Alice", "11": "30"},
	}
	b, err := json.Marshal(p)
	require.NoError(t, err)

	var decoded SubmissionPayload
	require.NoError(t, json.Unmarshal(b, &decoded))
	assert.Equal(t, p.FormID, decoded.FormID)
	assert.Equal(t, "Alice", decoded.Answers["10"])
}
