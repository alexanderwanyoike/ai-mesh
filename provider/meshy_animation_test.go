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

// meshyRigServer serves a rigging create, a finished rigging task whose
// basic_animations is the given value, and the GLB downloads it points at.
func meshyRigServer(t *testing.T, basicAnimations func(srvURL string) any) (srv *httptest.Server, payload *map[string]any) {
	t.Helper()
	pollInterval = time.Millisecond

	var got map[string]any
	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/rigging", func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "Bearer k" {
			t.Errorf("Authorization = %q, want Bearer k", auth)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		writeJSON(w, map[string]any{"result": "rig-1"})
	})
	mux.HandleFunc("/openapi/v1/rigging/rig-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status": "SUCCEEDED",
			"result": map[string]any{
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
	if u, _ := (*payload)["model_url"].(string); !strings.HasPrefix(u, "data:application/octet-stream;base64,") {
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
	srv, _ := meshyRigServer(t, func(string) any { return nil })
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
