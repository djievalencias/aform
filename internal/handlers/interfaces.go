package handlers

import "github.com/devops-institute/aform/internal/models"

// formProvider is the slice of FormService that handlers use. Defined here in
// the consumer package so tests can mock without touching the services package.
// *services.FormService satisfies this implicitly.
type formProvider interface {
	CreateForm(adminID int, title, description string) (*models.Form, error)
	GetFormByID(id int) (*models.Form, error)
	GetFormBySlug(slug string) (*models.Form, error)
	ListFormsByAdmin(adminID int) ([]models.Form, error)
	UpdateForm(id int, title, description string) error
	DeleteForm(id int) error
	TogglePublish(id int) error
	AddQuestion(formID int, qType, label string, options []string, position int, isRequired bool) (*models.Question, error)
	DeleteQuestion(questionID int) error
	GetNextPosition(formID int) int
}

// submissionProvider is the slice of SubmissionService that handlers use.
// *services.SubmissionService satisfies this implicitly.
type submissionProvider interface {
	GetSubmissions(formID int) ([]models.Submission, error)
}
