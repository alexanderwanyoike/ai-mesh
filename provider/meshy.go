package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

func init() { Register(&Meshy{}) }

const meshyDefaultModel = "latest"

// meshySmartTopology holds the models that build the mesh at the requested face
// count rather than remeshing a dense one.
var meshySmartTopology = map[string]bool{"meshy-t2": true, "meshy-t2.5": true}

// Meshy implements Provider using Meshy API v2. Image-to-3d and text-to-3d
// each make a textured model in one task.
type Meshy struct {
	HTTPClient *http.Client // overridable for tests
	BaseURL    string       // overridable for tests; default https://api.meshy.ai
}

func (m *Meshy) Name() string         { return "meshy" }
func (m *Meshy) DefaultModel() string { return meshyDefaultModel }
func (m *Meshy) APIKeyEnv() string    { return "MESHY_API_KEY" }
func (m *Meshy) APIKeyURL() string    { return "https://www.meshy.ai/api" }

func (m *Meshy) Models() []string {
	return []string{"latest", "meshy-7.5", "meshy-7.1", "meshy-6", "meshy-6-lite", "meshy-t2", "meshy-t2.5"}
}

func (m *Meshy) httpClient() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return http.DefaultClient
}

func (m *Meshy) baseURL() string {
	if m.BaseURL != "" {
		return m.BaseURL
	}
	return "https://api.meshy.ai"
}

type meshyCreateResponse struct {
	Result string `json:"result"`
}

// meshyTaskStatus is the part of the task object that every Meshy task kind
// (model, rigging, animation) shares.
type meshyTaskStatus struct {
	Status    string `json:"status"`
	TaskError struct {
		Message string `json:"message"`
	} `json:"task_error"`
}

// meshyTask is the API v2 task object. Every create returns it and the tasks
// route reads it for every task type.
type meshyTask struct {
	ID string `json:"id"`
	meshyTaskStatus
	Output json.RawMessage `json:"output"`
}

type meshyModelOutput struct {
	ModelURLs struct {
		GLB string `json:"glb"`
	} `json:"model_urls"`
}

// Submit fires an image-to-3d or a one-call text-to-3d job and returns its
// task ID.
func (m *Meshy) Submit(ctx context.Context, req *GenerateRequest) (string, error) {
	if req.APIKey == "" {
		return "", fmt.Errorf("no API key provided for meshy")
	}

	aiModel := req.Model
	if aiModel == "" {
		aiModel = m.DefaultModel()
	}
	payload := map[string]any{
		"should_texture": true,
		"texture_model":  meshyTextureModel(aiModel),
		"enable_pbr":     req.PBR,
		"target_formats": []string{"glb"},
	}
	if err := meshyGeometry(payload, aiModel, req); err != nil {
		return "", err
	}
	kind := "text-to-3d"
	if req.InputImage != nil {
		kind = "image-to-3d"
		payload["image_url"] = dataURI(req.InputImage, req.InputMIME)
	} else {
		payload["prompt"] = req.Prompt
	}

	id, err := m.createV2Task(ctx, req.APIKey, "/openapi/v2/"+kind, payload)
	if err != nil {
		return "", fmt.Errorf("creating %s task: %w", kind, err)
	}
	req.submitted(id)
	return id, nil
}

// Generate submits and waits for the result.
func (m *Meshy) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	id, err := m.Submit(ctx, req)
	if err != nil {
		return nil, err
	}
	return m.Fetch(ctx, req.APIKey, req.Model, id)
}

// Fetch waits for an already-submitted Meshy task (by ID) and returns the
// result. The tasks route reads every task type, so the model arg is unused.
func (m *Meshy) Fetch(ctx context.Context, apiKey, model, taskID string) (*GenerateResponse, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	var output meshyModelOutput
	if err := m.awaitV2Task(ctx, apiKey, taskID, &output); err != nil {
		return nil, err
	}
	glb := output.ModelURLs.GLB
	if glb == "" {
		return nil, fmt.Errorf("meshy task had no GLB URL")
	}
	data, err := download(ctx, m.httpClient(), glb)
	if err != nil {
		return nil, err
	}
	return &GenerateResponse{ModelData: data, Format: "glb", URL: glb}, nil
}

// meshyTextureModel picks the texture model that Meshy's v2 migration table
// gives for what v1 used with aiModel, so the textures stay the same.
func meshyTextureModel(aiModel string) string {
	if aiModel == "meshy-6-lite" {
		return "meshy-6-lite"
	}
	return "meshy-7"
}

// meshyGeometry adds the model and mesh-shaping options that image-to-3d and
// text-to-3d share.
func meshyGeometry(payload map[string]any, aiModel string, req *GenerateRequest) error {
	switch req.Topology {
	case "", "triangle", "quad":
	default:
		return fmt.Errorf("unknown topology %q (want triangle or quad)", req.Topology)
	}
	switch req.Pose {
	case "", "a-pose", "t-pose":
	default:
		return fmt.Errorf("unknown pose %q (want a-pose or t-pose)", req.Pose)
	}

	payload["ai_model"] = aiModel
	if req.Pose != "" {
		payload["pose_mode"] = req.Pose
	}
	if meshySmartTopology[aiModel] {
		if req.Topology == "quad" {
			return fmt.Errorf("smart topology models (%s) build triangle meshes only; drop --topology quad", aiModel)
		}
		// The CLI default is outside smart topology's ranges (meshy-t2 stops at
		// 15000), so only a chosen count is sent and Meshy picks otherwise.
		if req.FaceCountSet {
			payload["target_polycount"] = req.FaceCount
		}
		return nil
	}
	if req.FaceCount > 0 {
		payload["target_polycount"] = req.FaceCount
	}
	// Standard models ignore target_polycount and topology unless remeshing, and
	// a remesh replaces Meshy's native mesh, so it turns on only when the user
	// asks for a face count or a topology.
	if req.FaceCountSet || req.Topology != "" {
		payload["should_remesh"] = true
	}
	if req.Topology != "" {
		payload["topology"] = req.Topology
	}
	return nil
}

// awaitTask polls any Meshy task URL until it SUCCEEDED and decodes the
// finished task into out.
func (m *Meshy) awaitTask(ctx context.Context, headers map[string]string, taskURL string, out any) error {
	return poll(ctx, func() (bool, error) {
		var raw json.RawMessage
		if err := getJSON(ctx, m.httpClient(), taskURL, headers, &raw); err != nil {
			return false, fmt.Errorf("polling task: %w", err)
		}
		var task meshyTaskStatus
		if err := json.Unmarshal(raw, &task); err != nil {
			return false, fmt.Errorf("decoding task: %w", err)
		}
		switch task.Status {
		case "SUCCEEDED":
			if err := json.Unmarshal(raw, out); err != nil {
				return false, fmt.Errorf("decoding task: %w", err)
			}
			return true, nil
		case "PENDING", "IN_PROGRESS":
			return false, nil
		case "FAILED", "CANCELED":
			return false, fmt.Errorf("meshy task %s: %s", task.Status, task.TaskError.Message)
		default:
			return false, nil
		}
	})
}

// createV2Task posts an API v2 create and returns the new task's id.
func (m *Meshy) createV2Task(ctx context.Context, apiKey, path string, payload any) (string, error) {
	var created meshyTask
	if err := postJSON(ctx, m.httpClient(), m.baseURL()+path, m.headers(apiKey), payload, &created); err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", fmt.Errorf("meshy returned no task id")
	}
	return created.ID, nil
}

// awaitV2Task polls a task on the API v2 tasks route until it SUCCEEDED and
// decodes its output into out.
func (m *Meshy) awaitV2Task(ctx context.Context, apiKey, taskID string, out any) error {
	taskURL := m.baseURL() + "/openapi/v2/tasks/" + taskID
	return poll(ctx, func() (bool, error) {
		var task meshyTask
		if err := getJSON(ctx, m.httpClient(), taskURL, m.headers(apiKey), &task); err != nil {
			return false, fmt.Errorf("polling task: %w", err)
		}
		switch task.Status {
		case "SUCCEEDED":
			if err := json.Unmarshal(task.Output, out); err != nil {
				return false, fmt.Errorf("decoding task output: %w", err)
			}
			return true, nil
		case "FAILED", "CANCELED":
			return false, fmt.Errorf("meshy task %s: %s", task.Status, task.TaskError.Message)
		default:
			return false, nil
		}
	})
}

func (m *Meshy) headers(apiKey string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + apiKey}
}
