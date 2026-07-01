package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"

	"github.com/devops-institute/aform/internal/models"
	"github.com/google/uuid"
)

type FormService struct {
	db *sql.DB
}

func NewFormService(db *sql.DB) *FormService {
	return &FormService{db: db}
}

func (s *FormService) CreateForm(adminID int, title, description string) (*models.Form, error) {
	slug := uuid.New().String()[:8]
	var form models.Form
	err := s.db.QueryRow(
		`INSERT INTO forms (admin_id, title, description, slug) VALUES ($1, $2, $3, $4)
		 RETURNING id, admin_id, title, description, slug, is_published, created_at, updated_at`,
		adminID, title, description, slug,
	).Scan(&form.ID, &form.AdminID, &form.Title, &form.Description, &form.Slug,
		&form.IsPublished, &form.CreatedAt, &form.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("failed to create form: %w", err)
	}
	return &form, nil
}

func (s *FormService) GetFormByID(id int) (*models.Form, error) {
	var form models.Form
	err := s.db.QueryRow(
		`SELECT id, admin_id, title, description, slug, is_published, created_at, updated_at
		 FROM forms WHERE id = $1`, id,
	).Scan(&form.ID, &form.AdminID, &form.Title, &form.Description, &form.Slug,
		&form.IsPublished, &form.CreatedAt, &form.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	questions, err := s.GetQuestions(form.ID)
	if err != nil {
		return nil, err
	}
	form.Questions = questions
	return &form, nil
}

func (s *FormService) GetFormBySlug(slug string) (*models.Form, error) {
	var form models.Form
	err := s.db.QueryRow(
		`SELECT id, admin_id, title, description, slug, is_published, created_at, updated_at
		 FROM forms WHERE slug = $1`, slug,
	).Scan(&form.ID, &form.AdminID, &form.Title, &form.Description, &form.Slug,
		&form.IsPublished, &form.CreatedAt, &form.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	questions, err := s.GetQuestions(form.ID)
	if err != nil {
		return nil, err
	}
	form.Questions = questions
	return &form, nil
}

func (s *FormService) ListFormsByAdmin(adminID int) ([]models.Form, error) {
	rows, err := s.db.Query(
		`SELECT id, admin_id, title, description, slug, is_published, created_at, updated_at
		 FROM forms WHERE admin_id = $1 ORDER BY created_at DESC`, adminID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var forms []models.Form
	for rows.Next() {
		var f models.Form
		if err := rows.Scan(&f.ID, &f.AdminID, &f.Title, &f.Description, &f.Slug,
			&f.IsPublished, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, err
		}
		forms = append(forms, f)
	}
	return forms, nil
}

func (s *FormService) UpdateForm(id int, title, description string) error {
	_, err := s.db.Exec(
		`UPDATE forms SET title = $1, description = $2, updated_at = NOW() WHERE id = $3`,
		title, description, id,
	)
	return err
}

func (s *FormService) DeleteForm(id int) error {
	_, err := s.db.Exec(`DELETE FROM forms WHERE id = $1`, id)
	return err
}

func (s *FormService) TogglePublish(id int) error {
	_, err := s.db.Exec(
		`UPDATE forms SET is_published = NOT is_published, updated_at = NOW() WHERE id = $1`, id,
	)
	return err
}

// Question management

func (s *FormService) GetQuestions(formID int) ([]models.Question, error) {
	rows, err := s.db.Query(
		`SELECT id, form_id, type, label, options, position, is_required
		 FROM questions WHERE form_id = $1 ORDER BY position`, formID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var questions []models.Question
	for rows.Next() {
		var q models.Question
		var opts *string
		if err := rows.Scan(&q.ID, &q.FormID, &q.Type, &q.Label, &opts, &q.Position, &q.IsRequired); err != nil {
			return nil, err
		}
		if opts != nil {
			q.Options = json.RawMessage(*opts)
		}
		questions = append(questions, q)
	}
	return questions, nil
}

func (s *FormService) AddQuestion(formID int, qType, label string, options []string, position int, isRequired bool) (*models.Question, error) {
	var optsParam interface{}
	if len(options) > 0 {
		b, err := json.Marshal(options)
		if err != nil {
			return nil, err
		}
		optsParam = string(b)
	}
	var q models.Question
	var opts *string
	err := s.db.QueryRow(
		`INSERT INTO questions (form_id, type, label, options, position, is_required)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 RETURNING id, form_id, type, label, options, position, is_required`,
		formID, qType, label, optsParam, position, isRequired,
	).Scan(&q.ID, &q.FormID, &q.Type, &q.Label, &opts, &q.Position, &q.IsRequired)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		q.Options = json.RawMessage(*opts)
	}
	return &q, nil
}

func (s *FormService) DeleteQuestion(questionID int) error {
	_, err := s.db.Exec(`DELETE FROM questions WHERE id = $1`, questionID)
	return err
}

func (s *FormService) GetNextPosition(formID int) int {
	var pos int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(position), 0) + 1 FROM questions WHERE form_id = $1`, formID).Scan(&pos); err != nil {
		log.Printf("GetNextPosition(form_id=%d): scan failed, defaulting to 0: %v", formID, err)
	}
	return pos
}
