package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// meshyRigServer serves an API v2 rigging create, the finished rigging task
// whose basic_animations is the given value, and the GLB downloads it points at.
func meshyRigServer(t *testing.T, basicAnimations func(srvURL string) any) (srv *httptest.Server, payload *map[string]any) {
	t.Helper()
	pollInterval = time.Millisecond

	var got map[string]any
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v2/rigging", func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer k" {
			t.Errorf("Authorization = %q, want Bearer k", auth)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]any{"id": "rig-1", "type": "rig", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("/openapi/v2/tasks/rig-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id":     "rig-1",
			"type":   "rig",
			"status": "SUCCEEDED",
			"output": map[string]any{
				"rigged_character_glb_url": srvURL + "/rigged.glb",
				"basic_animations":         basicAnimations(srvURL),
			},
		})
	})
	mux.HandleFunc("/rigged.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("RIGGED")) })
	mux.HandleFunc("/walk.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("WALK")) })
	mux.HandleFunc("/run.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("RUN")) })

	srv = httptest.NewServer(mux)
	srvURL = srv.URL
	return srv, &got
}

func withBasicAnimations(srvURL string) any {
	return map[string]any{"walking_glb_url": srvURL + "/walk.glb", "running_glb_url": srvURL + "/run.glb"}
}

func TestMeshyRigTask(t *testing.T) {
	srv, payload := meshyRigServer(t, withBasicAnimations)
	defer srv.Close()

	var ids []string
	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Rig(context.Background(), &RigRequest{
		APIKey:          "k",
		TaskID:          "img-1",
		HeightMeters:    2.3,
		BasicAnimations: true,
		OnSubmit:        func(id string) { ids = append(ids, id) },
	})
	if err != nil {
		t.Fatalf("Rig: %v", err)
	}
	if (*payload)["input_task_id"] != "img-1" {
		t.Errorf("input_task_id = %v, want img-1", (*payload)["input_task_id"])
	}
	if v, ok := (*payload)["model_url"]; ok {
		t.Errorf("model_url = %v, want it left out", v)
	}
	if (*payload)["height_meters"] != 2.3 {
		t.Errorf("height_meters = %v, want 2.3", (*payload)["height_meters"])
	}
	if (*payload)["skeleton_template"] != "meshyrig" {
		t.Errorf("skeleton_template = %v, want meshyrig", (*payload)["skeleton_template"])
	}
	checkMeshyV2Params(t, "rig", *payload)
	if string(resp.ModelData) != "RIGGED" || string(resp.Walking) != "WALK" || string(resp.Running) != "RUN" {
		t.Errorf("rigged, walking, running = %q, %q, %q", resp.ModelData, resp.Walking, resp.Running)
	}
	if !reflect.DeepEqual(ids, []string{"rig-1"}) {
		t.Errorf("ids = %v, want [rig-1]", ids)
	}
}

func TestMeshyRigUploadsGLB(t *testing.T) {
	srv, payload := meshyRigServer(t, withBasicAnimations)
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Rig(context.Background(), &RigRequest{APIKey: "k", Model: []byte("glTF")})
	if err != nil {
		t.Fatalf("Rig: %v", err)
	}
	checkMeshyV2Params(t, "rig", *payload)
	if u, _ := (*payload)["model_url"].(string); !strings.HasPrefix(u, "data:model/gltf-binary;base64,") {
		t.Errorf("model_url = %q, want a GLB data URI", u)
	}
	for _, unset := range []string{"input_task_id", "height_meters"} {
		if v, ok := (*payload)[unset]; ok {
			t.Errorf("%s = %v, want it left out", unset, v)
		}
	}
	if resp.Walking != nil || resp.Running != nil {
		t.Errorf("basic animations downloaded without being asked for")
	}
}

func TestMeshyRigWithoutBasicAnimations(t *testing.T) {
	// v2 sends null for a clip it didn't make.
	srv, _ := meshyRigServer(t, func(string) any {
		return map[string]any{"walking_glb_url": nil, "running_glb_url": nil}
	})
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Rig(context.Background(), &RigRequest{APIKey: "k", TaskID: "img-1", BasicAnimations: true})
	if err != nil {
		t.Fatalf("Rig: %v", err)
	}
	if string(resp.ModelData) != "RIGGED" || resp.Walking != nil || resp.Running != nil {
		t.Errorf("rigged, walking, running = %q, %q, %q", resp.ModelData, resp.Walking, resp.Running)
	}
}

func TestMeshyRigNeedsOneInput(t *testing.T) {
	m := &Meshy{}
	for _, req := range []*RigRequest{
		{APIKey: "k"},
		{APIKey: "k", TaskID: "img-1", Model: []byte("glTF")},
	} {
		if _, err := m.Rig(context.Background(), req); err == nil {
			t.Errorf("Rig(%+v) = nil error, want one of task id or model required", req)
		}
	}
	if _, err := m.Rig(context.Background(), &RigRequest{TaskID: "img-1"}); err == nil || !strings.Contains(err.Error(), "no API key") {
		t.Errorf("expected missing-key error, got %v", err)
	}
}

// meshyAnimateServer serves an API v2 animation create, the finished animation
// task and its GLB download.
func meshyAnimateServer(t *testing.T) (srv *httptest.Server, payload *map[string]any) {
	t.Helper()
	pollInterval = time.Millisecond

	var got map[string]any
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v2/animations", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]any{"id": "anim-1", "type": "animate", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("/openapi/v2/tasks/anim-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id":     "anim-1",
			"type":   "animate",
			"status": "SUCCEEDED",
			"output": map[string]any{"animation_glb_url": srvURL + "/anim.glb"},
		})
	})
	mux.HandleFunc("/anim.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ANIM")) })

	srv = httptest.NewServer(mux)
	srvURL = srv.URL
	return srv, &got
}

func TestMeshyAnimateOneAction(t *testing.T) {
	srv, payload := meshyAnimateServer(t)
	defer srv.Close()

	var ids []string
	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Animate(context.Background(), &AnimateRequest{
		APIKey:    "k",
		RigTaskID: "rig-1",
		ActionIDs: []int{14},
		OnSubmit:  func(id string) { ids = append(ids, id) },
	})
	if err != nil {
		t.Fatalf("Animate: %v", err)
	}
	checkMeshyV2Params(t, "animate", *payload)
	if (*payload)["rig_task_id"] != "rig-1" {
		t.Errorf("rig_task_id = %v, want rig-1", (*payload)["rig_task_id"])
	}
	if (*payload)["action_id"] != float64(14) {
		t.Errorf("action_id = %v, want 14", (*payload)["action_id"])
	}
	if v, ok := (*payload)["action_ids"]; ok {
		t.Errorf("action_ids = %v, want it left out for one action", v)
	}
	if string(resp.ModelData) != "ANIM" {
		t.Errorf("ModelData = %q, want ANIM", resp.ModelData)
	}
	if !reflect.DeepEqual(ids, []string{"anim-1"}) {
		t.Errorf("ids = %v, want [anim-1]", ids)
	}
}

func TestMeshyAnimateSeveralActions(t *testing.T) {
	srv, payload := meshyAnimateServer(t)
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	if _, err := m.Animate(context.Background(), &AnimateRequest{APIKey: "k", RigTaskID: "rig-1", ActionIDs: []int{14, 0, 92}}); err != nil {
		t.Fatalf("Animate: %v", err)
	}
	checkMeshyV2Params(t, "animate", *payload)
	if got := (*payload)["action_ids"]; !reflect.DeepEqual(got, []any{float64(14), float64(0), float64(92)}) {
		t.Errorf("action_ids = %v, want [14 0 92]", got)
	}
	if v, ok := (*payload)["action_id"]; ok {
		t.Errorf("action_id = %v, want it left out for several actions", v)
	}
}

func TestMeshyAnimateValidates(t *testing.T) {
	m := &Meshy{}
	for name, req := range map[string]*AnimateRequest{
		"no key":           {RigTaskID: "rig-1", ActionIDs: []int{1}},
		"no rig task":      {APIKey: "k", ActionIDs: []int{1}},
		"no actions":       {APIKey: "k", RigTaskID: "rig-1"},
		"too many actions": {APIKey: "k", RigTaskID: "rig-1", ActionIDs: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
	} {
		if _, err := m.Animate(context.Background(), req); err == nil {
			t.Errorf("%s: Animate = nil error, want a validation error", name)
		}
	}
}

func TestMeshyActions(t *testing.T) {
	var gotQuery, gotAuth string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v2/animations/library", func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotAuth = r.URL.RawQuery, r.Header.Get("Authorization")
		writeJSON(w, []map[string]any{
			{"action_id": 0, "name": "Idle", "key": "Idle", "category": "DailyActions", "sub_category": "Idle", "preview_url": "https://example.com/0.gif"},
			{"action_id": 14, "name": "Walking Woman", "key": "Walking_Woman", "category": "WalkAndRun", "sub_category": "Walking", "preview_url": "https://example.com/14.gif"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	got, err := m.Actions(context.Background(), "k", ActionFilter{Search: "walk", Category: "WalkAndRun", SubCategory: "Walking"})
	if err != nil {
		t.Fatalf("Actions: %v", err)
	}
	want := []Action{
		{ID: 0, Name: "Idle", Category: "DailyActions", SubCategory: "Idle"},
		{ID: 14, Name: "Walking Woman", Category: "WalkAndRun", SubCategory: "Walking"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Actions = %+v, want %+v", got, want)
	}
	if gotAuth != "Bearer k" {
		t.Errorf("Authorization = %q, want Bearer k", gotAuth)
	}
	if gotQuery != "category=WalkAndRun&search=walk&sub_category=Walking" {
		t.Errorf("query = %q", gotQuery)
	}

	if _, err := m.Actions(context.Background(), "k", ActionFilter{}); err != nil {
		t.Fatalf("Actions: %v", err)
	}
	if gotQuery != "" {
		t.Errorf("unfiltered query = %q, want none", gotQuery)
	}
}
