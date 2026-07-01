package services

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"

	"github.com/devops-institute/aform/internal/models"
)

func ExportCSV(w io.Writer, questions []models.Question, submissions []models.Submission) error {
	writer := csv.NewWriter(w)
	defer writer.Flush()

	// Header row
	header := []string{"Submission ID", "Submitted At"}
	for _, q := range questions {
		header = append(header, q.Label)
	}
	if err := writer.Write(header); err != nil {
		return fmt.Errorf("failed to write CSV header: %w", err)
	}

	// Build a map of question_id -> column index for fast lookup
	qIndex := make(map[int]int)
	for i, q := range questions {
		qIndex[q.ID] = i
	}

	// Data rows
	for _, sub := range submissions {
		row := make([]string, len(header))
		row[0] = strconv.Itoa(sub.ID)
		row[1] = sub.SubmittedAt.Format("2006-01-02 15:04:05")

		for _, ans := range sub.Answers {
			if idx, ok := qIndex[ans.QuestionID]; ok {
				row[idx+2] = ans.Value
			}
		}

		if err := writer.Write(row); err != nil {
			return fmt.Errorf("failed to write CSV row: %w", err)
		}
	}

	return nil
}
