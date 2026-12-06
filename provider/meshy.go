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

// Meshy implements Provider using the Meshy OpenAPI. It supports both
// image-to-3d (single stage) and text-to-3d (preview then refine).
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

type meshyTask struct {
	ModelURLs struct {
		GLB string `json:"glb"`
	} `json:"model_urls"`
	ConsumedCredits int `json:"consumed_credits"`
}

// Submit fires a job and returns its task ID. Image-to-3d only: text-to-3d is a
// two-stage (preview then refine) flow and cannot be detached behind one ID.
func (m *Meshy) Submit(ctx context.Context, req *GenerateRequest) (string, error) {
	if req.APIKey == "" {
		return "", fmt.Errorf("no API key provided for meshy")
	}
	if req.InputImage == nil {
		return "", fmt.Errorf("meshy text-to-3d is two-stage and cannot be submitted detached; run without --no-wait")
	}

	aiModel := req.Model
	if aiModel == "" {
		aiModel = m.DefaultModel()
	}
	payload := map[string]any{
		"image_url":      dataURI(req.InputImage, req.InputMIME),
		"should_texture": true,
		"enable_pbr":     req.PBR,
		"target_formats": []string{"glb"},
	}
	if err := meshyGeometry(payload, aiModel, req); err != nil {
		return "", err
	}

	var created meshyCreateResponse
	if err := postJSON(ctx, m.httpClient(), m.baseURL()+"/openapi/v1/image-to-3d", m.headers(req.APIKey), payload, &created); err != nil {
		return "", fmt.Errorf("creating image-to-3d task: %w", err)
	}
	if created.Result == "" {
		return "", fmt.Errorf("meshy create returned no task id")
	}
	req.submitted(created.Result)
	return created.Result, nil
}

// Generate submits and waits for the result.
func (m *Meshy) Generate(ctx context.Context, req *GenerateRequest) (*GenerateResponse, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}

	var task *meshyTask
	var err error
	if req.InputImage != nil {
		id, serr := m.Submit(ctx, req)
		if serr != nil {
			return nil, serr
		}
		task, err = m.waitForTask(ctx, m.headers(req.APIKey), m.baseURL()+"/openapi/v1/image-to-3d/"+id)
	} else {
		aiModel := req.Model
		if aiModel == "" {
			aiModel = m.DefaultModel()
		}
		task, err = m.textTo3D(ctx, req.APIKey, aiModel, req)
	}
	if err != nil {
		return nil, err
	}
	return m.resultFromTask(ctx, task)
}

// Fetch waits for an already-submitted Meshy task (by ID) and returns the
// result. It auto-detects image-to-3d (v1) vs text-to-3d (v2) tasks, so the
// model arg is unused.
func (m *Meshy) Fetch(ctx context.Context, apiKey, model, taskID string) (*GenerateResponse, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	headers := m.headers(apiKey)
	taskURL := m.baseURL() + "/openapi/v1/image-to-3d/" + taskID
	var probe meshyTask
	if err := getJSON(ctx, m.httpClient(), taskURL, headers, &probe); err != nil {
		// Not an image task; try the text-to-3d endpoint.
		taskURL = m.baseURL() + "/openapi/v2/text-to-3d/" + taskID
	}
	task, err := m.waitForTask(ctx, headers, taskURL)
	if err != nil {
		return nil, err
	}
	return m.resultFromTask(ctx, task)
}

func (m *Meshy) resultFromTask(ctx context.Context, task *meshyTask) (*GenerateResponse, error) {
	if task.ModelURLs.GLB == "" {
		return nil, fmt.Errorf("meshy task had no GLB URL")
	}
	data, err := download(ctx, m.httpClient(), task.ModelURLs.GLB)
	if err != nil {
		return nil, err
	}
	return &GenerateResponse{ModelData: data, Format: "glb", URL: task.ModelURLs.GLB}, nil
}

func (m *Meshy) textTo3D(ctx context.Context, apiKey, aiModel string, req *GenerateRequest) (*meshyTask, error) {
	headers := m.headers(apiKey)
	textURL := m.baseURL() + "/openapi/v2/text-to-3d"

	// Stage 1: preview (geometry).
	preview := map[string]any{
		"mode":           "preview",
		"prompt":         req.Prompt,
		"target_formats": []string{"glb"},
	}
	if err := meshyGeometry(preview, aiModel, req); err != nil {
		return nil, err
	}
	var previewCreated meshyCreateResponse
	if err := postJSON(ctx, m.httpClient(), textURL, headers, preview, &previewCreated); err != nil {
		return nil, fmt.Errorf("creating text-to-3d preview: %w", err)
	}
	if previewCreated.Result == "" {
		return nil, fmt.Errorf("meshy preview returned no task id")
	}
	req.submitted(previewCreated.Result)
	if _, err := m.waitForTask(ctx, headers, textURL+"/"+previewCreated.Result); err != nil {
		return nil, err
	}

	// Stage 2: refine (texture) using the preview task id.
	refine := map[string]any{
		"mode":            "refine",
		"preview_task_id": previewCreated.Result,
		"enable_pbr":      req.PBR,
		"target_formats":  []string{"glb"},
	}
	// Refine accepts only standard models and otherwise inherits the preview's.
	if !meshySmartTopology[aiModel] {
		refine["ai_model"] = aiModel
	}
	var refineCreated meshyCreateResponse
	if err := postJSON(ctx, m.httpClient(), textURL, headers, refine, &refineCreated); err != nil {
		return nil, fmt.Errorf("creating text-to-3d refine: %w", err)
	}
	if refineCreated.Result == "" {
		return nil, fmt.Errorf("meshy refine returned no task id")
	}
	req.submitted(refineCreated.Result)
	return m.waitForTask(ctx, headers, textURL+"/"+refineCreated.Result)
}

// meshyGeometry adds the model and mesh-shaping options that image-to-3d and
// the text-to-3d preview share.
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
		payload["model_type"] = "smart-topology"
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

// waitForTask polls a Meshy model task URL until it SUCCEEDED and returns it.
func (m *Meshy) waitForTask(ctx context.Context, headers map[string]string, taskURL string) (*meshyTask, error) {
	var task meshyTask
	if err := m.awaitTask(ctx, headers, taskURL, &task); err != nil {
		return nil, err
	}
	return &task, nil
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

func (m *Meshy) headers(apiKey string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + apiKey}
}
