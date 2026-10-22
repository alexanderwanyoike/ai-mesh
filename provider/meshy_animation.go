package provider

import (
	"context"
	"fmt"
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
