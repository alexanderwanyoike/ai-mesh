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

func TestMeshyImageToMesh(t *testing.T) {
	pollInterval = time.Millisecond

	var srvURL string
	var gotPayload map[string]any
	var gotAuth string

	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)
		writeJSON(w, map[string]any{"result": "img-1"})
	})
	mux.HandleFunc("/openapi/v1/image-to-3d/img-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status":     "SUCCEEDED",
			"model_urls": map[string]any{"glb": srvURL + "/m.glb"},
		})
	})
	mux.HandleFunc("/m.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("MESHY_GLB"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Generate(context.Background(), &GenerateRequest{
		APIKey:     "test-key",
		InputImage: []byte("imagebytes"),
		InputMIME:  "image/png",
		FaceCount:  30000,
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(resp.ModelData) != "MESHY_GLB" {
		t.Errorf("ModelData = %q", resp.ModelData)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("Authorization = %q, want Bearer test-key", gotAuth)
	}
	if img, _ := gotPayload["image_url"].(string); !strings.HasPrefix(img, "data:image/png;base64,") {
		t.Errorf("image_url = %q, want data URI", img)
	}
	if gotPayload["should_texture"].(bool) != true {
		t.Errorf("should_texture = %v, want true", gotPayload["should_texture"])
	}
	if gotPayload["target_polycount"].(float64) != 30000 {
		t.Errorf("target_polycount = %v", gotPayload["target_polycount"])
	}
}

func TestMeshyTextToMeshTwoStage(t *testing.T) {
	pollInterval = time.Millisecond

	var srvURL string
	var modes []string

	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v2/text-to-3d", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mode, _ := body["mode"].(string)
		modes = append(modes, mode)
		if mode == "preview" {
			writeJSON(w, map[string]any{"result": "prev-1"})
			return
		}
		// refine: must carry the preview task id
		if body["preview_task_id"] != "prev-1" {
			t.Errorf("refine preview_task_id = %v, want prev-1", body["preview_task_id"])
		}
		writeJSON(w, map[string]any{"result": "ref-1"})
	})
	mux.HandleFunc("/openapi/v2/text-to-3d/prev-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "SUCCEEDED", "model_urls": map[string]any{}})
	})
	mux.HandleFunc("/openapi/v2/text-to-3d/ref-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status":     "SUCCEEDED",
			"model_urls": map[string]any{"glb": srvURL + "/t.glb"},
		})
	})
	mux.HandleFunc("/t.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("TEXT_GLB"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Generate(context.Background(), &GenerateRequest{APIKey: "test-key", Prompt: "a low-poly chest"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(resp.ModelData) != "TEXT_GLB" {
		t.Errorf("ModelData = %q, want TEXT_GLB", resp.ModelData)
	}
	if len(modes) != 2 || modes[0] != "preview" || modes[1] != "refine" {
		t.Errorf("modes = %v, want [preview refine]", modes)
	}
}

func TestMeshyTaskFailed(t *testing.T) {
	pollInterval = time.Millisecond

	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"result": "img-1"})
	})
	mux.HandleFunc("/openapi/v1/image-to-3d/img-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status":     "FAILED",
			"task_error": map[string]any{"message": "bad image"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := m.Generate(context.Background(), &GenerateRequest{APIKey: "test-key", InputImage: []byte("x"), InputMIME: "image/png"})
	if err == nil || !strings.Contains(err.Error(), "bad image") {
		t.Errorf("expected failed-task error, got %v", err)
	}
}

func TestMeshyRequiresKey(t *testing.T) {
	m := &Meshy{}
	_, err := m.Generate(context.Background(), &GenerateRequest{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "no API key") {
		t.Errorf("expected missing-key error, got %v", err)
	}
}

func TestMeshySubmitImageReturnsID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"result": "task-xyz"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	id, err := m.Submit(context.Background(), &GenerateRequest{APIKey: "k", InputImage: []byte("x"), InputMIME: "image/png"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if id != "task-xyz" {
		t.Errorf("id = %q, want task-xyz", id)
	}
}

func TestMeshySubmitTextRejected(t *testing.T) {
	m := &Meshy{}
	_, err := m.Submit(context.Background(), &GenerateRequest{APIKey: "k", Prompt: "a chest"})
	if err == nil || !strings.Contains(err.Error(), "two-stage") {
		t.Errorf("expected two-stage rejection, got %v", err)
	}
}

func TestMeshyFetchImageByID(t *testing.T) {
	pollInterval = time.Millisecond

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d/task-7", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"status":     "SUCCEEDED",
			"model_urls": map[string]any{"glb": srvURL + "/m.glb"},
		})
	})
	mux.HandleFunc("/m.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("MFETCH")) })

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	resp, err := m.Fetch(context.Background(), "k", "", "task-7")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(resp.ModelData) != "MFETCH" {
		t.Errorf("ModelData = %q, want MFETCH", resp.ModelData)
	}
}

// meshySubmitPayload runs Submit against a stub create endpoint and returns the
// body Meshy received.
func meshySubmitPayload(t *testing.T, req *GenerateRequest) (map[string]any, error) {
	t.Helper()
	var got map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		writeJSON(w, map[string]any{"result": "task-1"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	req.APIKey = "k"
	if req.InputImage == nil {
		req.InputImage, req.InputMIME = []byte("x"), "image/png"
	}
	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := m.Submit(context.Background(), req)
	return got, err
}

func TestMeshyImageDefaultsToLatest(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got["ai_model"] != "latest" {
		t.Errorf("ai_model = %v, want latest", got["ai_model"])
	}
}

// meshyTextPayloads runs a text-to-3d Generate against stub endpoints and
// returns the preview and refine bodies Meshy received.
func meshyTextPayloads(t *testing.T, req *GenerateRequest) (preview, refine map[string]any) {
	t.Helper()
	pollInterval = time.Millisecond

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v2/text-to-3d", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["mode"] == "preview" {
			preview = body
			writeJSON(w, map[string]any{"result": "prev-1"})
			return
		}
		refine = body
		writeJSON(w, map[string]any{"result": "ref-1"})
	})
	mux.HandleFunc("/openapi/v2/text-to-3d/prev-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "SUCCEEDED"})
	})
	mux.HandleFunc("/openapi/v2/text-to-3d/ref-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "SUCCEEDED", "model_urls": map[string]any{"glb": srvURL + "/t.glb"}})
	})
	mux.HandleFunc("/t.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("GLB")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	req.APIKey = "k"
	if req.Prompt == "" {
		req.Prompt = "a crate"
	}
	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	if _, err := m.Generate(context.Background(), req); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return preview, refine
}

func TestMeshyRemeshesWhenFacesSet(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{FaceCount: 25000, FaceCountSet: true})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got["should_remesh"] != true {
		t.Errorf("should_remesh = %v, want true", got["should_remesh"])
	}
	if got["target_polycount"] != float64(25000) {
		t.Errorf("target_polycount = %v, want 25000", got["target_polycount"])
	}

	preview, _ := meshyTextPayloads(t, &GenerateRequest{FaceCount: 25000, FaceCountSet: true})
	if preview["should_remesh"] != true || preview["target_polycount"] != float64(25000) {
		t.Errorf("preview should_remesh = %v, target_polycount = %v, want true, 25000",
			preview["should_remesh"], preview["target_polycount"])
	}
}

func TestMeshyKeepsNativeMeshWhenFacesDefaulted(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{FaceCount: 50000})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, ok := got["should_remesh"]; ok {
		t.Errorf("should_remesh = %v, want it left out", got["should_remesh"])
	}
}

func TestMeshySmartTopology(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{Model: "meshy-t2.5", FaceCount: 25000, FaceCountSet: true})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got["model_type"] != "smart-topology" {
		t.Errorf("model_type = %v, want smart-topology", got["model_type"])
	}
	if got["ai_model"] != "meshy-t2.5" {
		t.Errorf("ai_model = %v, want meshy-t2.5", got["ai_model"])
	}
	if got["target_polycount"] != float64(25000) {
		t.Errorf("target_polycount = %v, want 25000", got["target_polycount"])
	}
	for _, rejected := range []string{"should_remesh", "topology", "image_enhancement", "remove_lighting"} {
		if v, ok := got[rejected]; ok {
			t.Errorf("%s = %v, want it left out for smart topology", rejected, v)
		}
	}
}

func TestMeshySmartTopologyLeavesDefaultFacesToMeshy(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{Model: "meshy-t2", FaceCount: 50000})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if v, ok := got["target_polycount"]; ok {
		t.Errorf("target_polycount = %v, want it left out", v)
	}
}

func TestMeshyTextSmartTopology(t *testing.T) {
	preview, refine := meshyTextPayloads(t, &GenerateRequest{Model: "meshy-t2", FaceCount: 8000, FaceCountSet: true})
	if preview["model_type"] != "smart-topology" || preview["ai_model"] != "meshy-t2" {
		t.Errorf("preview model_type = %v, ai_model = %v, want smart-topology, meshy-t2",
			preview["model_type"], preview["ai_model"])
	}
	if v, ok := refine["ai_model"]; ok {
		t.Errorf("refine ai_model = %v, want it left out so the preview's is inherited", v)
	}
}

func TestMeshyTopologyRemeshes(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{FaceCount: 50000, Topology: "quad"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got["topology"] != "quad" {
		t.Errorf("topology = %v, want quad", got["topology"])
	}
	if got["should_remesh"] != true {
		t.Errorf("should_remesh = %v, want true since topology only applies to a remesh", got["should_remesh"])
	}
}

func TestMeshySmartTopologyTopology(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{Model: "meshy-t2", Topology: "triangle"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if v, ok := got["topology"]; ok {
		t.Errorf("topology = %v, want it left out for smart topology", v)
	}

	_, err = meshySubmitPayload(t, &GenerateRequest{Model: "meshy-t2", Topology: "quad"})
	if err == nil || !strings.Contains(err.Error(), "quad") {
		t.Errorf("expected quad rejection for smart topology, got %v", err)
	}
}

func TestMeshyUnknownTopology(t *testing.T) {
	_, err := meshySubmitPayload(t, &GenerateRequest{Topology: "hex"})
	if err == nil || !strings.Contains(err.Error(), "topology") {
		t.Errorf("expected unknown-topology error, got %v", err)
	}
}

func TestMeshyPose(t *testing.T) {
	for _, model := range []string{"latest", "meshy-t2.5"} {
		got, err := meshySubmitPayload(t, &GenerateRequest{Model: model, Pose: "a-pose"})
		if err != nil {
			t.Fatalf("Submit %s: %v", model, err)
		}
		if got["pose_mode"] != "a-pose" {
			t.Errorf("%s pose_mode = %v, want a-pose", model, got["pose_mode"])
		}
	}

	preview, refine := meshyTextPayloads(t, &GenerateRequest{Pose: "t-pose"})
	if preview["pose_mode"] != "t-pose" {
		t.Errorf("preview pose_mode = %v, want t-pose", preview["pose_mode"])
	}
	if v, ok := refine["pose_mode"]; ok {
		t.Errorf("refine pose_mode = %v, want it left out", v)
	}
}

func TestMeshyUnknownPose(t *testing.T) {
	_, err := meshySubmitPayload(t, &GenerateRequest{Pose: "star"})
	if err == nil || !strings.Contains(err.Error(), "pose") {
		t.Errorf("expected unknown-pose error, got %v", err)
	}
}

func TestMeshyReportsSubmittedTaskIDs(t *testing.T) {
	pollInterval = time.Millisecond

	var srvURL string
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/image-to-3d", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"result": "img-1"})
	})
	mux.HandleFunc("/openapi/v1/image-to-3d/img-1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "SUCCEEDED", "model_urls": map[string]any{"glb": srvURL + "/m.glb"}})
	})
	mux.HandleFunc("/m.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("GLB")) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	var ids []string
	m := &Meshy{HTTPClient: srv.Client(), BaseURL: srv.URL}
	_, err := m.Generate(context.Background(), &GenerateRequest{
		APIKey: "k", InputImage: []byte("x"), InputMIME: "image/png",
		OnSubmit: func(id string) { ids = append(ids, id) },
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !reflect.DeepEqual(ids, []string{"img-1"}) {
		t.Errorf("image ids = %v, want [img-1]", ids)
	}

	ids = nil
	meshyTextPayloads(t, &GenerateRequest{OnSubmit: func(id string) { ids = append(ids, id) }})
	if !reflect.DeepEqual(ids, []string{"prev-1", "ref-1"}) {
		t.Errorf("text ids = %v, want [prev-1 ref-1]", ids)
	}
}

func TestMeshy75IsAStandardModel(t *testing.T) {
	got, err := meshySubmitPayload(t, &GenerateRequest{Model: "meshy-7.5", FaceCount: 25000, FaceCountSet: true})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got["ai_model"] != "meshy-7.5" {
		t.Errorf("ai_model = %v, want meshy-7.5", got["ai_model"])
	}
	if v, ok := got["model_type"]; ok {
		t.Errorf("model_type = %v, want it left out for a standard model", v)
	}
	if got["should_remesh"] != true || got["target_polycount"] != float64(25000) {
		t.Errorf("should_remesh = %v, target_polycount = %v, want true, 25000",
			got["should_remesh"], got["target_polycount"])
	}

	_, refine := meshyTextPayloads(t, &GenerateRequest{Model: "meshy-7.5"})
	if refine["ai_model"] != "meshy-7.5" {
		t.Errorf("refine ai_model = %v, want meshy-7.5", refine["ai_model"])
	}
}
