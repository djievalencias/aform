package models

import (
	"encoding/json"
	"log"
	"time"
)

type Admin struct {
	ID           int       `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

type Form struct {
	ID          int       `json:"id"`
	AdminID     int       `json:"admin_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Slug        string    `json:"slug"`
	IsPublished bool      `json:"is_published"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Questions   []Question `json:"questions,omitempty"`
}

type Question struct {
	ID         int              `json:"id"`
	FormID     int              `json:"form_id"`
	Type       string           `json:"type"`
	Label      string           `json:"label"`
	Options    json.RawMessage  `json:"options,omitempty"`
	Position   int              `json:"position"`
	IsRequired bool             `json:"is_required"`
}

func (q *Question) OptionsList() []string {
	if q.Options == nil {
		return nil
	}
	var opts []string
	if err := json.Unmarshal(q.Options, &opts); err != nil {
		log.Printf("Question %d: malformed options JSON: %v", q.ID, err)
		return nil
	}
	return opts
}

type Submission struct {
	ID          int       `json:"id"`
	FormID      int       `json:"form_id"`
	SubmittedAt time.Time `json:"submitted_at"`
	Answers     []Answer  `json:"answers,omitempty"`
}

type Answer struct {
	ID           int    `json:"id"`
	SubmissionID int    `json:"submission_id"`
	QuestionID   int    `json:"question_id"`
	Value        string `json:"value"`
}

// SubmissionPayload is the message sent via RabbitMQ
type SubmissionPayload struct {
	FormID  int               `json:"form_id"`
	Answers map[string]string `json:"answers"` // question_id (as string) -> value
}
