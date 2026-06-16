package image

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/sunls24/gox/network/header"
)

type taskSubmitRequest struct {
	ClientTaskID string
	Prompt       string
	Model        string
	Size         string
	images       []string
}

type openAIImageGenerationRequest struct {
	Model     string           `json:"model"`
	Prompt    string           `json:"prompt"`
	Size      string           `json:"size,omitempty"`
	ExtraBody *openAIExtraBody `json:"extra_body,omitempty"`
}

// openAIExtraBody 承载 Agnes 高级工作流扩展参数。
// 注意：response_format 不能放在请求体顶层，否则上游返回 400。
type openAIExtraBody struct {
	ResponseFormat string   `json:"response_format,omitempty"`
	Image          []string `json:"image,omitempty"`
}

type openAIImageGenerationResponse struct {
	Created int64         `json:"created"`
	Data    []openAIImage `json:"data"`
}

type openAIImage struct {
	URL           string `json:"url"`
	B64JSON       string `json:"b64_json"`
	RevisedPrompt string `json:"revised_prompt"`
}

type upstreamTaskList struct {
	Items      []upstreamTask `json:"items"`
	MissingIDs []string       `json:"missing_ids"`
}

type upstreamTask struct {
	ID          string              `json:"id"`
	Status      string              `json:"status"`
	Mode        string              `json:"mode"`
	Model       string              `json:"model"`
	Size        string              `json:"size"`
	Data        []upstreamTaskImage `json:"data"`
	Error       string              `json:"error"`
	CreatedAt   string              `json:"created_at"`
	UpdatedAt   string              `json:"updated_at"`
	DirectImage bool                `json:"-"`
}

type upstreamTaskImage struct {
	URL           string `json:"url"`
	RevisedPrompt string `json:"revised_prompt"`
}

// submitGenerationTask 统一提交文生图与图生图。
// Agnes 两种工作流都走 /v1/images/generations，图生图通过 extra_body.image 提供。
func (c *Client) submitGenerationTask(ctx context.Context, body taskSubmitRequest, mode string) (upstreamTask, error) {
	reqBody := openAIImageGenerationRequest{
		Model:  body.Model,
		Prompt: body.Prompt,
		Size:   body.Size,
		ExtraBody: &openAIExtraBody{
			ResponseFormat: "url",
		},
	}
	if len(body.images) > 0 {
		reqBody.ExtraBody.Image = body.images
	}

	data, err := c.http.Post(
		ctx,
		c.openAIBaseURL+"/images/generations",
		reqBody,
		header.New().ContentTypeJSON().Authorization(c.apiKey).Get()...,
	)
	if err != nil {
		return upstreamTask{}, err
	}
	return decodeOpenAIImageResponse(body, data, mode)
}

func upstreamStatusError(status string, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%s", status)
	}
	return fmt.Errorf("%s: %s", status, strings.TrimSpace(string(data)))
}

func decodeTask(data []byte) (upstreamTask, error) {
	var task upstreamTask
	if err := json.Unmarshal(data, &task); err != nil {
		return upstreamTask{}, err
	}
	return task, nil
}

func decodeOpenAIImageResponse(body taskSubmitRequest, data []byte, mode string) (upstreamTask, error) {
	var resp openAIImageGenerationResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return upstreamTask{}, err
	}
	if len(resp.Data) == 0 {
		return upstreamTask{}, fmt.Errorf("上游未返回图片")
	}

	images := make([]upstreamTaskImage, 0, len(resp.Data))
	for _, item := range resp.Data {
		imageURL := strings.TrimSpace(item.URL)
		if imageURL == "" && strings.TrimSpace(item.B64JSON) != "" {
			imageURL = "data:image/png;base64," + strings.TrimSpace(item.B64JSON)
		}
		if imageURL == "" {
			continue
		}
		images = append(images, upstreamTaskImage{
			URL:           imageURL,
			RevisedPrompt: item.RevisedPrompt,
		})
	}
	if len(images) == 0 {
		return upstreamTask{}, fmt.Errorf("上游未返回可用图片")
	}

	return upstreamTask{
		ID:          body.ClientTaskID,
		Status:      "completed",
		Mode:        mode,
		Model:       body.Model,
		Size:        body.Size,
		Data:        images,
		DirectImage: true,
	}, nil
}

func (c *Client) fetchTask(ctx context.Context, id string) (upstreamTask, bool, error) {
	data, err := c.http.Get(
		ctx,
		c.taskAPIRoot+"/api/image-tasks?ids="+url.QueryEscape(id),
		header.New().Authorization(c.apiKey).Get()...,
	)
	if err != nil {
		return upstreamTask{}, false, err
	}

	var resp upstreamTaskList
	if err := json.Unmarshal(data, &resp); err != nil {
		return upstreamTask{}, false, err
	}
	for _, task := range resp.Items {
		if task.ID == id {
			return task, false, nil
		}
	}
	for _, missing := range resp.MissingIDs {
		if missing == id {
			return upstreamTask{}, true, nil
		}
	}
	return upstreamTask{}, true, nil
}

func (c *Client) taskResponse(task upstreamTask) GenerateResponse {
	status := mapStatus(task.Status)
	first := firstImage(task)
	image := ""
	if status == "completed" {
		image = first.URL
		if !task.DirectImage && validImageURL(image) {
			image = "/api/images/tasks/" + task.ID + "/image"
		}
	}
	mode := "text"
	if task.Mode == "edit" || task.Mode == "edits" || task.Mode == "image" {
		mode = "image"
	}
	return GenerateResponse{
		ID:            task.ID,
		Mode:          mode,
		Size:          task.Size,
		Image:         image,
		Status:        status,
		Error:         task.Error,
		RevisedPrompt: first.RevisedPrompt,
		CreatedAt:     task.CreatedAt,
		UpdatedAt:     task.UpdatedAt,
	}
}

func mapStatus(status string) string {
	switch status {
	case "queued", "running":
		return status
	case "success", "completed":
		return "completed"
	case "error", "failed":
		return "failed"
	default:
		return "queued"
	}
}

func firstImage(task upstreamTask) upstreamTaskImage {
	if len(task.Data) == 0 {
		return upstreamTaskImage{}
	}
	return task.Data[0]
}

func firstImageURL(task upstreamTask) string {
	return strings.TrimSpace(firstImage(task).URL)
}
