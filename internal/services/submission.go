package services

import (
	"database/sql"
	"fmt"
	"strconv"

	"github.com/devops-institute/aform/internal/models"
)

type SubmissionService struct {
	db *sql.DB
}

func NewSubmissionService(db *sql.DB) *SubmissionService {
	return &SubmissionService{db: db}
}

func (s *SubmissionService) SaveSubmission(payload models.SubmissionPayload) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()

	var submissionID int
	err = tx.QueryRow(
		`INSERT INTO submissions (form_id) VALUES ($1) RETURNING id`,
		payload.FormID,
	).Scan(&submissionID)
	if err != nil {
		return fmt.Errorf("failed to insert submission: %w", err)
	}

	for qIDStr, value := range payload.Answers {
		qID, err := strconv.Atoi(qIDStr)
		if err != nil {
			continue
		}
		_, err = tx.Exec(
			`INSERT INTO answers (submission_id, question_id, value) VALUES ($1, $2, $3)`,
			submissionID, qID, value,
		)
		if err != nil {
			return fmt.Errorf("failed to insert answer: %w", err)
		}
	}

	return tx.Commit()
}

func (s *SubmissionService) GetSubmissions(formID int) ([]models.Submission, error) {
	rows, err := s.db.Query(
		`SELECT id, form_id, submitted_at FROM submissions WHERE form_id = $1 ORDER BY submitted_at DESC`,
		formID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var submissions []models.Submission
	for rows.Next() {
		var sub models.Submission
		if err := rows.Scan(&sub.ID, &sub.FormID, &sub.SubmittedAt); err != nil {
			return nil, err
		}
		submissions = append(submissions, sub)
	}

	for i := range submissions {
		answers, err := s.GetAnswers(submissions[i].ID)
		if err != nil {
			return nil, err
		}
		submissions[i].Answers = answers
	}

	return submissions, nil
}

func (s *SubmissionService) GetAnswers(submissionID int) ([]models.Answer, error) {
	rows, err := s.db.Query(
		`SELECT id, submission_id, question_id, value FROM answers WHERE submission_id = $1`,
		submissionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var answers []models.Answer
	for rows.Next() {
		var a models.Answer
		if err := rows.Scan(&a.ID, &a.SubmissionID, &a.QuestionID, &a.Value); err != nil {
			return nil, err
		}
		answers = append(answers, a)
	}
	return answers, nil
}

func (s *SubmissionService) CountSubmissions(formID int) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM submissions WHERE form_id = $1`, formID).Scan(&count)
	return count, err
}
