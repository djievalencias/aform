package handlers

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/devops-institute/aform/internal/models"
	"github.com/devops-institute/aform/internal/queue"
	"github.com/devops-institute/aform/internal/storage"
	"github.com/gin-gonic/gin"
)

type FormHandler struct {
	formService formProvider
	publisher   queue.Publisher
}

func NewFormHandler(fs formProvider, pub queue.Publisher) *FormHandler {
	return &FormHandler{formService: fs, publisher: pub}
}

func (h *FormHandler) ShowForm(c *gin.Context) {
	slug := c.Param("slug")
	form, err := h.formService.GetFormBySlug(slug)
	if err != nil || form == nil || !form.IsPublished {
		c.HTML(http.StatusNotFound, "form.html", gin.H{
			"Error": "Form not found",
		})
		return
	}

	c.HTML(http.StatusOK, "form.html", gin.H{
		"Form": form,
	})
}

func (h *FormHandler) SubmitForm(c *gin.Context) {
	slug := c.Param("slug")
	form, err := h.formService.GetFormBySlug(slug)
	if err != nil || form == nil || !form.IsPublished {
		c.HTML(http.StatusNotFound, "form.html", gin.H{
			"Error": "Form not found",
		})
		return
	}

	answers := make(map[string]string)
	for _, q := range form.Questions {
		qIDStr := fmt.Sprintf("%d", q.ID)
		fieldName := "q_" + qIDStr

		if q.Type == "file" {
			file, header, err := c.Request.FormFile(fieldName)
			if err != nil {
				// No file uploaded for this question
				continue
			}
			defer file.Close()

			if storage.S3Client == nil {
				c.HTML(http.StatusServiceUnavailable, "form.html", gin.H{
					"Form":  form,
					"Error": "File upload is not configured on this server",
				})
				return
			}

			ct := header.Header.Get("Content-Type")
			if !storage.IsImageContentType(ct) {
				c.HTML(http.StatusBadRequest, "form.html", gin.H{
					"Form":  form,
					"Error": fmt.Sprintf("Only image files are allowed for '%s'", q.Label),
				})
				return
			}

			// Compress image to max 2MB
			compressed, finalCT, err := storage.CompressImage(file, ct)
			if err != nil {
				log.Printf("Failed to compress image: %v", err)
				c.HTML(http.StatusInternalServerError, "form.html", gin.H{
					"Form":  form,
					"Error": "Failed to process uploaded image",
				})
				return
			}

			// Upload to S3
			key := fmt.Sprintf("forms/%s/q%d/%d_%s", slug, q.ID, time.Now().UnixMilli(), header.Filename)
			fileURL, err := storage.S3Client.Upload(compressed, key, finalCT)
			if err != nil {
				log.Printf("Failed to upload to S3: %v", err)
				c.HTML(http.StatusInternalServerError, "form.html", gin.H{
					"Form":  form,
					"Error": "Failed to upload file",
				})
				return
			}

			answers[qIDStr] = fileURL

		} else if q.Type == "checkbox" {
			values := c.PostFormArray(fieldName)
			if len(values) > 0 {
				combined, _ := json.Marshal(values)
				answers[qIDStr] = string(combined)
			}
		} else {
			value := c.PostForm(fieldName)
			if value != "" {
				answers[qIDStr] = value
			}
		}
	}

	payload := models.SubmissionPayload{
		FormID:  form.ID,
		Answers: answers,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		c.HTML(http.StatusInternalServerError, "form.html", gin.H{
			"Form":  form,
			"Error": "Failed to process submission",
		})
		return
	}

	if err := h.publisher.Publish(body); err != nil {
		c.HTML(http.StatusInternalServerError, "form.html", gin.H{
			"Form":  form,
			"Error": "Failed to submit form. Please try again.",
		})
		return
	}

	c.Redirect(http.StatusFound, "/f/"+slug+"/thank-you")
}

func (h *FormHandler) ThankYou(c *gin.Context) {
	c.HTML(http.StatusOK, "thankyou.html", gin.H{})
}
