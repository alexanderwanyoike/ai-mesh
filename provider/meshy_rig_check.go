package provider

import (
	"context"
	"fmt"
)

type RigCheckRequest struct {
	APIKey   string
	TaskID   string
	OnSubmit func(jobID string)
}

type RigCheckResponse struct {
	Riggable      bool             `json:"riggable"`
	Animatable    bool             `json:"animatable"`
	AnimationType string           `json:"animation_type"`
	Reasons       []RigCheckReason `json:"reasons"`
}

type RigCheckReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (m *Meshy) RigCheck(ctx context.Context, req *RigCheckRequest) (*RigCheckResponse, error) {
	if req.APIKey == "" {
		return nil, fmt.Errorf("no API key provided for meshy")
	}
	if req.TaskID == "" {
		return nil, fmt.Errorf("rig check needs a model task id")
	}

	id, err := m.createTask(ctx, req.APIKey, "/openapi/v2/rigging/check", map[string]string{"input_task_id": req.TaskID})
	if err != nil {
		return nil, fmt.Errorf("creating rig check task: %w", err)
	}
	if req.OnSubmit != nil {
		req.OnSubmit(id)
	}
	var result *RigCheckResponse
	if err := m.awaitTask(ctx, req.APIKey, id, &result); err != nil {
		return nil, err
	}
	if result == nil || result.AnimationType == "" {
		return nil, fmt.Errorf("meshy rig check task had no result")
	}
	return result, nil
}
