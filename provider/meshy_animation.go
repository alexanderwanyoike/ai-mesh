package provider

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const DefaultSkeletonTemplate = "mixamo"

var skeletonTemplates = []string{
	"meshyrig", DefaultSkeletonTemplate, "ue5_mannequin", "max_biped",
	"unity_humanoid", "maya_human_ik", "blender_rigify_basic_human",
	"cc5_hd_neutral_base", "daz_genesis9",
}

// RigRequest asks Meshy to auto-rig a humanoid character. Set exactly one of
// TaskID and Model.
type RigRequest struct {
	APIKey           string
	TaskID           string // a finished Meshy model task
	Model            []byte // a GLB to upload instead, facing +Z
	SkeletonTemplate string
	IncludeFingers   bool
	HeightMeters     float64            // character height; 0 keeps the model's own size
	BasicAnimations  bool               // also download the walking and running clips
	OnSubmit         func(jobID string) // receives the rig task id once it exists
}

// RigResponse holds the rigged character and, when asked for and offered,
// Meshy's basic walking and running clips (nil otherwise).
type RigResponse struct {
	ModelData []byte
	URL       string
	Walking   []byte
	Running   []byte
}

type meshyRigOutput struct {
	RiggedCharacterGLBURL string `json:"rigged_character_glb_url"`
	BasicAnimations       struct {
		WalkingGLBURL string `json:"walking_glb_url"`
		RunningGLBURL string `json:"running_glb_url"`
	} `json:"basic_animations"`
}

// Rig auto-rigs a humanoid biped and waits for the rigged GLB.
func (m *Meshy) Rig(ctx context.Context, req *RigRequest) (*RigResponse, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	if (req.TaskID == "") == (req.Model == nil) {
		return nil, fmt.Errorf("rig needs exactly one of a model task id or a GLB")
	}

	skeleton := req.SkeletonTemplate
	if skeleton == "" {
		skeleton = DefaultSkeletonTemplate
	}
	if !slices.Contains(skeletonTemplates, skeleton) {
		return nil, fmt.Errorf("unknown skeleton template %q (available: %s)", skeleton, strings.Join(skeletonTemplates, ", "))
	}
	payload := map[string]any{"skeleton_template": skeleton}
	if req.IncludeFingers {
		payload["include_fingers"] = true
	}
	if req.TaskID != "" {
		payload["input_task_id"] = req.TaskID
	} else {
		payload["model_url"] = dataURI(req.Model, "model/gltf-binary")
	}
	if req.HeightMeters > 0 {
		payload["height_meters"] = req.HeightMeters
	}

	id, err := m.createTask(ctx, req.APIKey, "/openapi/v2/rigging", payload)
	if err != nil {
		return nil, fmt.Errorf("creating rigging task: %w", err)
	}
	if req.OnSubmit != nil {
		req.OnSubmit(id)
	}
	var task meshyRigOutput
	if err := m.awaitTask(ctx, req.APIKey, id, &task); err != nil {
		return nil, err
	}

	url := task.RiggedCharacterGLBURL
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
	clips := task.BasicAnimations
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

type meshyAnimationOutput struct {
	AnimationGLBURL string `json:"animation_glb_url"`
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

	id, err := m.createTask(ctx, req.APIKey, "/openapi/v2/animations", payload)
	if err != nil {
		return nil, fmt.Errorf("creating animation task: %w", err)
	}
	if req.OnSubmit != nil {
		req.OnSubmit(id)
	}
	var task meshyAnimationOutput
	if err := m.awaitTask(ctx, req.APIKey, id, &task); err != nil {
		return nil, err
	}

	url := task.AnimationGLBURL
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
	libraryURL := m.baseURL() + "/openapi/v2/animations/library"
	if len(query) > 0 {
		libraryURL += "?" + query.Encode()
	}

	var actions []Action
	if err := getJSON(ctx, m.httpClient(), libraryURL, m.headers(apiKey), &actions); err != nil {
		return nil, fmt.Errorf("listing animation library: %w", err)
	}
	return actions, nil
}
