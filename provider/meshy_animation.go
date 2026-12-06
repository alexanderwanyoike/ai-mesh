package provider

import (
	"context"
	"fmt"
	"net/url"
)

// RigRequest asks Meshy to auto-rig a humanoid character. Set exactly one of
// TaskID and Model.
type RigRequest struct {
	APIKey          string
	TaskID          string             // a finished Meshy model task
	Model           []byte             // a GLB to upload instead, facing +Z
	HeightMeters    float64            // character height; 0 keeps Meshy's 1.7
	BasicAnimations bool               // also download the walking and running clips
	OnSubmit        func(jobID string) // receives the rig task id once it exists
}

// RigResponse holds the rigged character and, when asked for and offered,
// Meshy's basic walking and running clips (nil otherwise).
type RigResponse struct {
	ModelData []byte
	URL       string
	Walking   []byte
	Running   []byte
}

type meshyRigTask struct {
	Result struct {
		RiggedCharacterGLBURL string `json:"rigged_character_glb_url"`
		BasicAnimations       struct {
			WalkingGLBURL string `json:"walking_glb_url"`
			RunningGLBURL string `json:"running_glb_url"`
		} `json:"basic_animations"`
	} `json:"result"`
}

// Rig auto-rigs a humanoid biped and waits for the rigged GLB.
func (m *Meshy) Rig(ctx context.Context, req *RigRequest) (*RigResponse, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	if (req.TaskID == "") == (req.Model == nil) {
		return nil, fmt.Errorf("rig needs exactly one of a model task id or a GLB")
	}

	payload := map[string]any{}
	if req.TaskID != "" {
		payload["input_task_id"] = req.TaskID
	} else {
		// Meshy's model uploads take application/octet-stream data URIs.
		payload["model_url"] = dataURI(req.Model, "application/octet-stream")
	}
	if req.HeightMeters > 0 {
		payload["height_meters"] = req.HeightMeters
	}

	id, err := m.createTask(ctx, req.APIKey, "/openapi/v1/rigging", payload)
	if err != nil {
		return nil, fmt.Errorf("creating rigging task: %w", err)
	}
	if req.OnSubmit != nil {
		req.OnSubmit(id)
	}
	var task meshyRigTask
	if err := m.awaitTask(ctx, m.headers(req.APIKey), m.baseURL()+"/openapi/v1/rigging/"+id, &task); err != nil {
		return nil, err
	}

	url := task.Result.RiggedCharacterGLBURL
	if url == "" {
		return nil, fmt.Errorf("meshy rigging task had no GLB URL")
	}
	resp := &RigResponse{URL: url}
	if resp.ModelData, err = download(ctx, m.httpClient(), url); err != nil {
		return nil, err
	}
	if !req.BasicAnimations {
		return resp, nil
	}
	clips := task.Result.BasicAnimations
	if clips.WalkingGLBURL != "" {
		if resp.Walking, err = download(ctx, m.httpClient(), clips.WalkingGLBURL); err != nil {
			return nil, err
		}
	}
	if clips.RunningGLBURL != "" {
		if resp.Running, err = download(ctx, m.httpClient(), clips.RunningGLBURL); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

// AnimateRequest asks Meshy to animate a rigged character with clips from its
// animation library.
type AnimateRequest struct {
	APIKey    string
	RigTaskID string             // a finished Meshy rigging task
	ActionIDs []int              // 1 to 10 library action ids, one clip each in the GLB
	OnSubmit  func(jobID string) // receives the animation task id once it exists
}

type meshyAnimationTask struct {
	Result struct {
		AnimationGLBURL string `json:"animation_glb_url"`
	} `json:"result"`
}

// Animate applies library actions to a rigged character and waits for the
// animated GLB.
func (m *Meshy) Animate(ctx context.Context, req *AnimateRequest) (*GenerateResponse, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	if req.RigTaskID == "" {
		return nil, fmt.Errorf("animate needs a rig task id")
	}
	if n := len(req.ActionIDs); n < 1 || n > 10 {
		return nil, fmt.Errorf("animate takes 1 to 10 actions, got %d", n)
	}

	payload := map[string]any{"rig_task_id": req.RigTaskID}
	if len(req.ActionIDs) == 1 {
		payload["action_id"] = req.ActionIDs[0]
	} else {
		payload["action_ids"] = req.ActionIDs
	}

	id, err := m.createTask(ctx, req.APIKey, "/openapi/v1/animations", payload)
	if err != nil {
		return nil, fmt.Errorf("creating animation task: %w", err)
	}
	if req.OnSubmit != nil {
		req.OnSubmit(id)
	}
	var task meshyAnimationTask
	if err := m.awaitTask(ctx, m.headers(req.APIKey), m.baseURL()+"/openapi/v1/animations/"+id, &task); err != nil {
		return nil, err
	}

	url := task.Result.AnimationGLBURL
	if url == "" {
		return nil, fmt.Errorf("meshy animation task had no GLB URL")
	}
	data, err := download(ctx, m.httpClient(), url)
	if err != nil {
		return nil, err
	}
	return &GenerateResponse{ModelData: data, Format: "glb", URL: url}, nil
}

// Action is one entry in Meshy's animation library.
type Action struct {
	ID          int    `json:"action_id"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	SubCategory string `json:"sub_category"`
}

// ActionFilter narrows the animation library; empty fields match everything.
type ActionFilter struct {
	Search      string
	Category    string
	SubCategory string
}

// Actions lists Meshy's animation library, whose ids Animate takes.
func (m *Meshy) Actions(ctx context.Context, apiKey string, filter ActionFilter) ([]Action, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	query := url.Values{}
	for key, value := range map[string]string{
		"search":       filter.Search,
		"category":     filter.Category,
		"sub_category": filter.SubCategory,
	} {
		if value != "" {
			query.Set(key, value)
		}
	}
	libraryURL := m.baseURL() + "/openapi/v1/animations/library"
	if len(query) > 0 {
		libraryURL += "?" + query.Encode()
	}

	var actions []Action
	if err := getJSON(ctx, m.httpClient(), libraryURL, m.headers(apiKey), &actions); err != nil {
		return nil, fmt.Errorf("listing animation library: %w", err)
	}
	return actions, nil
}

// createTask posts a Meshy task and returns its id.
func (m *Meshy) createTask(ctx context.Context, apiKey, path string, payload any) (string, error) {
	var created meshyCreateResponse
	if err := postJSON(ctx, m.httpClient(), m.baseURL()+path, m.headers(apiKey), payload, &created); err != nil {
		return "", err
	}
	if created.Result == "" {
		return "", fmt.Errorf("meshy returned no task id")
	}
	return created.Result, nil
}
