package handlers

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/devops-institute/aform/internal/services"
	"github.com/devops-institute/aform/internal/storage"
	"github.com/gin-gonic/gin"
)

type AdminHandler struct {
	formService       formProvider
	submissionService submissionProvider
}

func NewAdminHandler(fs formProvider, ss submissionProvider) *AdminHandler {
	return &AdminHandler{formService: fs, submissionService: ss}
}

func (h *AdminHandler) Dashboard(c *gin.Context) {
	adminID := c.GetInt("admin_id")
	forms, err := h.formService.ListFormsByAdmin(adminID)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "dashboard.html", gin.H{"Error": "Failed to load forms"})
		return
	}
	c.HTML(http.StatusOK, "dashboard.html", gin.H{
		"Forms": forms,
		"Email": c.GetString("email"),
	})
}

func (h *AdminHandler) NewFormPage(c *gin.Context) {
	c.HTML(http.StatusOK, "form_new.html", gin.H{
		"Email": c.GetString("email"),
	})
}

func (h *AdminHandler) CreateForm(c *gin.Context) {
	adminID := c.GetInt("admin_id")
	title := c.PostForm("title")
	description := c.PostForm("description")

	if title == "" {
		c.HTML(http.StatusOK, "form_new.html", gin.H{
			"Error": "Title is required",
			"Email": c.GetString("email"),
		})
		return
	}

	form, err := h.formService.CreateForm(adminID, title, description)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "form_new.html", gin.H{
			"Error": "Failed to create form",
			"Email": c.GetString("email"),
		})
		return
	}

	c.Redirect(http.StatusFound, fmt.Sprintf("/admin/forms/%d/edit", form.ID))
}

func (h *AdminHandler) EditFormPage(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	form, err := h.formService.GetFormByID(id)
	if err != nil || form == nil {
		c.Redirect(http.StatusFound, "/admin/dashboard")
		return
	}
	c.HTML(http.StatusOK, "form_edit.html", gin.H{
		"Form":  form,
		"Email": c.GetString("email"),
	})
}

func (h *AdminHandler) UpdateForm(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	title := c.PostForm("title")
	description := c.PostForm("description")

	if err := h.formService.UpdateForm(id, title, description); err != nil {
		c.HTML(http.StatusInternalServerError, "form_edit.html", gin.H{"Error": "Failed to update form"})
		return
	}
	c.Redirect(http.StatusFound, fmt.Sprintf("/admin/forms/%d/edit", id))
}

func (h *AdminHandler) DeleteForm(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.formService.DeleteForm(id); err != nil {
		log.Printf("DeleteForm(id=%d) failed: %v", id, err)
	}
	c.Redirect(http.StatusFound, "/admin/dashboard")
}

func (h *AdminHandler) TogglePublish(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.formService.TogglePublish(id); err != nil {
		log.Printf("TogglePublish(id=%d) failed: %v", id, err)
	}
	c.Redirect(http.StatusFound, fmt.Sprintf("/admin/forms/%d/edit", id))
}

func (h *AdminHandler) AddQuestion(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	qType := c.PostForm("type")
	label := c.PostForm("label")
	optionsStr := c.PostForm("options")
	isRequired := c.PostForm("is_required") == "on"

	var options []string
	if optionsStr != "" {
		for _, o := range strings.Split(optionsStr, "\n") {
			o = strings.TrimSpace(o)
			if o != "" {
				options = append(options, o)
			}
		}
	}

	position := h.formService.GetNextPosition(id)
	if _, err := h.formService.AddQuestion(id, qType, label, options, position, isRequired); err != nil {
		log.Printf("AddQuestion(form_id=%d) failed: %v", id, err)
	}

	c.Redirect(http.StatusFound, fmt.Sprintf("/admin/forms/%d/edit", id))
}

func (h *AdminHandler) DeleteQuestion(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	qID, _ := strconv.Atoi(c.Param("qid"))
	if err := h.formService.DeleteQuestion(qID); err != nil {
		log.Printf("DeleteQuestion(qid=%d) failed: %v", qID, err)
	}
	c.Redirect(http.StatusFound, fmt.Sprintf("/admin/forms/%d/edit", id))
}

func (h *AdminHandler) SubmissionsPage(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	form, err := h.formService.GetFormByID(id)
	if err != nil || form == nil {
		c.Redirect(http.StatusFound, "/admin/dashboard")
		return
	}

	submissions, err := h.submissionService.GetSubmissions(id)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "submissions.html", gin.H{"Error": "Failed to load submissions"})
		return
	}

	// Build set of file question IDs for presigning and template rendering
	fileQuestionIDs := make(map[int]bool)
	for _, q := range form.Questions {
		if q.Type == "file" {
			fileQuestionIDs[q.ID] = true
		}
	}

	// Generate presigned URLs for private file answers
	if storage.S3Client != nil && !storage.S3Client.IsPublic() && len(fileQuestionIDs) > 0 {
		for i := range submissions {
			for j := range submissions[i].Answers {
				ans := &submissions[i].Answers[j]
				if fileQuestionIDs[ans.QuestionID] && ans.Value != "" {
					presigned, err := storage.S3Client.PresignURL(ans.Value, 15*time.Minute)
					if err != nil {
						log.Printf("Failed to presign URL for answer %d: %v", ans.ID, err)
						continue
					}
					ans.Value = presigned
				}
			}
		}
	}

	c.HTML(http.StatusOK, "submissions.html", gin.H{
		"Form":            form,
		"Submissions":     submissions,
		"Email":           c.GetString("email"),
		"FileQuestionIDs": fileQuestionIDs,
	})
}

func (h *AdminHandler) DownloadCSV(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	form, err := h.formService.GetFormByID(id)
	if err != nil || form == nil {
		c.Status(http.StatusNotFound)
		return
	}

	submissions, err := h.submissionService.GetSubmissions(id)
	if err != nil {
		c.Status(http.StatusInternalServerError)
		return
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-submissions.csv"`, form.Slug))

	if err := services.ExportCSV(c.Writer, form.Questions, submissions); err != nil {
		// Headers already sent; can't change response. Log and let the truncated
		// CSV reach the client — better than a half-rendered HTML error page.
		log.Printf("ExportCSV(form_id=%d) failed mid-stream: %v", id, err)
	}
}
