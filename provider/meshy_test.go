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

const (
	meshyImagePath = "/openapi/v2/image-to-3d"
	meshyTextPath  = "/openapi/v2/text-to-3d"
)

// meshyStub is a Meshy API v2 server. Each create route answers with a task
// object whose id is taskID. The tasks route serves the statuses in waiting
// first, then the finished task. Any other path, such as a v1 route, gets 404.
type meshyStub struct {
	srv     *httptest.Server
	taskID  string
	waiting []string                  // statuses to serve before the finished task
	reads   int                       // reads on the tasks route
	task    map[string]any            // the finished task the tasks route serves
	bodies  map[string]map[string]any // create bodies by path
	auth    string
}

func newMeshyStub(t *testing.T, taskID string) *meshyStub {
	t.Helper()
	pollInterval = time.Millisecond

	s := &meshyStub{taskID: taskID, bodies: map[string]map[string]any{}}
	mux := http.NewServeMux()
	create := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.auth = r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.bodies[r.URL.Path] = body
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]any{"id": s.taskID, "status": "PENDING", "output": nil})
	}
	mux.HandleFunc(meshyImagePath, create)
	mux.HandleFunc(meshyTextPath, create)
	mux.HandleFunc("/openapi/v2/tasks/"+taskID, func(w http.ResponseWriter, r *http.Request) {
		s.reads++
		if len(s.waiting) > 0 {
			status := s.waiting[0]
			s.waiting = s.waiting[1:]
			writeJSON(w, map[string]any{"id": s.taskID, "status": status, "task_error": nil, "output": nil})
			return
		}
		writeJSON(w, s.task)
	})
	mux.HandleFunc("/m.glb", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("MESHY_GLB")) })
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)

	s.task = map[string]any{
		"id":         taskID,
		"status":     "SUCCEEDED",
		"task_error": nil,
		"output":     map[string]any{"model_urls": map[string]any{"glb": s.srv.URL + "/m.glb"}},
	}
	return s
}

func (s *meshyStub) meshy() *Meshy {
	return &Meshy{HTTPClient: s.srv.Client(), BaseURL: s.srv.URL}
}

// meshyImagePayload runs an image Submit and returns the body Meshy received.
func meshyImagePayload(t *testing.T, req *GenerateRequest) (map[string]any, error) {
	t.Helper()
	s := newMeshyStub(t, "task-1")
	req.APIKey = "k"
	if req.InputImage == nil {
		req.InputImage, req.InputMIME = []byte("x"), "image/png"
	}
	_, err := s.meshy().Submit(context.Background(), req)
	return s.bodies[meshyImagePath], err
}

// meshyTextPayload runs a text Submit and returns the body Meshy received.
func meshyTextPayload(t *testing.T, req *GenerateRequest) (map[string]any, error) {
	t.Helper()
	s := newMeshyStub(t, "task-1")
	req.APIKey = "k"
	if req.Prompt == "" {
		req.Prompt = "a crate"
	}
	_, err := s.meshy().Submit(context.Background(), req)
	return s.bodies[meshyTextPath], err
}

// meshyPayloads runs the request as image to 3D and as text to 3D, since both
// take the same geometry and texture options.
func meshyPayloads(t *testing.T, req GenerateRequest) map[string]map[string]any {
	t.Helper()
	image, text := req, req
	imageBody, err := meshyImagePayload(t, &image)
	if err != nil {
		t.Fatalf("image Submit: %v", err)
	}
	textBody, err := meshyTextPayload(t, &text)
	if err != nil {
		t.Fatalf("text Submit: %v", err)
	}
	return map[string]map[string]any{"image": imageBody, "text": textBody}
}

func TestMeshyImageToMesh(t *testing.T) {
	s := newMeshyStub(t, "img-1")
	resp, err := s.meshy().Generate(context.Background(), &GenerateRequest{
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
	if s.auth != "Bearer test-key" {
		t.Errorf("Authorization = %q, want Bearer test-key", s.auth)
	}
	got := s.bodies[meshyImagePath]
	if img, _ := got["image_url"].(string); !strings.HasPrefix(img, "data:image/png;base64,") {
		t.Errorf("image_url = %q, want data URI", img)
	}
	if got["should_texture"] != true {
		t.Errorf("should_texture = %v, want true", got["should_texture"])
	}
	if got["target_polycount"] != float64(30000) {
		t.Errorf("target_polycount = %v", got["target_polycount"])
	}
	if !reflect.DeepEqual(got["target_formats"], []any{"glb"}) {
		t.Errorf("target_formats = %v, want [glb]", got["target_formats"])
	}
}

func TestMeshyTextToMeshInOneCall(t *testing.T) {
	s := newMeshyStub(t, "txt-1")
	resp, err := s.meshy().Generate(context.Background(), &GenerateRequest{APIKey: "test-key", Prompt: "a low-poly chest", PBR: true})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(resp.ModelData) != "MESHY_GLB" {
		t.Errorf("ModelData = %q, want MESHY_GLB", resp.ModelData)
	}
	got := s.bodies[meshyTextPath]
	if got["prompt"] != "a low-poly chest" {
		t.Errorf("prompt = %v", got["prompt"])
	}
	for _, legacy := range []string{"mode", "preview_task_id"} {
		if v, ok := got[legacy]; ok {
			t.Errorf("%s = %v, want it left out of a one-call task", legacy, v)
		}
	}
	if got["should_texture"] != true || got["enable_pbr"] != true {
		t.Errorf("should_texture = %v, enable_pbr = %v, want true, true", got["should_texture"], got["enable_pbr"])
	}
	if !reflect.DeepEqual(got["target_formats"], []any{"glb"}) {
		t.Errorf("target_formats = %v, want [glb]", got["target_formats"])
	}
}

func TestMeshyTaskFailed(t *testing.T) {
	s := newMeshyStub(t, "img-1")
	s.task = map[string]any{
		"id":         "img-1",
		"status":     "FAILED",
		"task_error": map[string]any{"type": "invalid_input", "message": "bad image"},
		"output":     nil,
	}
	_, err := s.meshy().Generate(context.Background(), &GenerateRequest{APIKey: "test-key", InputImage: []byte("x"), InputMIME: "image/png"})
	if err == nil || !strings.Contains(err.Error(), "bad image") {
		t.Errorf("expected failed-task error, got %v", err)
	}
}

func TestMeshyWaitsForTheTask(t *testing.T) {
	s := newMeshyStub(t, "img-1")
	s.waiting = []string{"PENDING", "IN_PROGRESS"}
	resp, err := s.meshy().Generate(context.Background(), &GenerateRequest{APIKey: "k", InputImage: []byte("x"), InputMIME: "image/png"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if string(resp.ModelData) != "MESHY_GLB" {
		t.Errorf("ModelData = %q, want MESHY_GLB", resp.ModelData)
	}
	if s.reads != 3 {
		t.Errorf("task reads = %d, want 3", s.reads)
	}
}

func TestMeshyTaskCanceled(t *testing.T) {
	s := newMeshyStub(t, "img-1")
	s.task = map[string]any{"id": "img-1", "status": "CANCELED", "task_error": nil, "output": nil}
	_, err := s.meshy().Fetch(context.Background(), "k", "", "img-1")
	if err == nil || !strings.Contains(err.Error(), "CANCELED") {
		t.Errorf("expected canceled-task error, got %v", err)
	}
}

func TestMeshyRequiresKey(t *testing.T) {
	m := &Meshy{}
	_, err := m.Generate(context.Background(), &GenerateRequest{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "no API key") {
		t.Errorf("expected missing-key error, got %v", err)
	}
}

func TestMeshySubmitReturnsID(t *testing.T) {
	for name, req := range map[string]*GenerateRequest{
		"image": {APIKey: "k", InputImage: []byte("x"), InputMIME: "image/png"},
		"text":  {APIKey: "k", Prompt: "a chest"},
	} {
		s := newMeshyStub(t, "task-xyz")
		id, err := s.meshy().Submit(context.Background(), req)
		if err != nil {
			t.Fatalf("%s Submit: %v", name, err)
		}
		if id != "task-xyz" {
			t.Errorf("%s id = %q, want task-xyz", name, id)
		}
	}
}

func TestMeshyFetchByID(t *testing.T) {
	s := newMeshyStub(t, "task-7")
	resp, err := s.meshy().Fetch(context.Background(), "k", "", "task-7")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if string(resp.ModelData) != "MESHY_GLB" {
		t.Errorf("ModelData = %q, want MESHY_GLB", resp.ModelData)
	}
}

func TestMeshyDefaultsToLatest(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{}) {
		if got["ai_model"] != "latest" {
			t.Errorf("%s ai_model = %v, want latest", kind, got["ai_model"])
		}
	}
}

// Meshy's v2 migration table gives the texture model that v1 used for each
// ai_model, so these keep the v1 textures.
func TestMeshyTextureModelKeepsV1Textures(t *testing.T) {
	for aiModel, want := range map[string]string{
		"latest":       "meshy-7",
		"meshy-7.5":    "meshy-7",
		"meshy-7.1":    "meshy-7",
		"meshy-6":      "meshy-7",
		"meshy-6-lite": "meshy-6-lite",
		"meshy-t2":     "meshy-7",
		"meshy-t2.5":   "meshy-7",
		// Meshy points this alias at its newest Smart Topology model.
		"meshy-smart-topology-latest": "meshy-7",
	} {
		for kind, got := range meshyPayloads(t, GenerateRequest{Model: aiModel}) {
			if got["texture_model"] != want {
				t.Errorf("%s %s texture_model = %v, want %s", kind, aiModel, got["texture_model"], want)
			}
		}
	}
}

func TestMeshyRemeshesWhenFacesSet(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{FaceCount: 25000, FaceCountSet: true}) {
		if got["should_remesh"] != true || got["target_polycount"] != float64(25000) {
			t.Errorf("%s should_remesh = %v, target_polycount = %v, want true, 25000",
				kind, got["should_remesh"], got["target_polycount"])
		}
	}
}

func TestMeshyKeepsNativeMeshWhenFacesDefaulted(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{FaceCount: 50000}) {
		if v, ok := got["should_remesh"]; ok {
			t.Errorf("%s should_remesh = %v, want it left out", kind, v)
		}
	}
}

func TestMeshySmartTopology(t *testing.T) {
	for _, model := range []string{"meshy-t2.5", "meshy-smart-topology-latest"} {
		testMeshySmartTopology(t, model)
	}
}

func testMeshySmartTopology(t *testing.T, model string) {
	t.Helper()
	for kind, got := range meshyPayloads(t, GenerateRequest{Model: model, FaceCount: 25000, FaceCountSet: true}) {
		if got["ai_model"] != model {
			t.Errorf("%s ai_model = %v, want %s", kind, got["ai_model"], model)
		}
		if got["target_polycount"] != float64(25000) {
			t.Errorf("%s target_polycount = %v, want 25000", kind, got["target_polycount"])
		}
		// v2 picks Smart Topology from ai_model alone and rejects model_type.
		for _, rejected := range []string{"model_type", "should_remesh", "topology", "image_enhancement", "remove_lighting"} {
			if v, ok := got[rejected]; ok {
				t.Errorf("%s %s %s = %v, want it left out for smart topology", kind, model, rejected, v)
			}
		}
	}
}

func TestMeshySmartTopologyLeavesDefaultFacesToMeshy(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{Model: "meshy-t2", FaceCount: 50000}) {
		if v, ok := got["target_polycount"]; ok {
			t.Errorf("%s target_polycount = %v, want it left out", kind, v)
		}
	}
}

func TestMeshyTopologyRemeshes(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{FaceCount: 50000, Topology: "quad"}) {
		if got["topology"] != "quad" {
			t.Errorf("%s topology = %v, want quad", kind, got["topology"])
		}
		if got["should_remesh"] != true {
			t.Errorf("%s should_remesh = %v, want true since topology only applies to a remesh", kind, got["should_remesh"])
		}
	}
}

func TestMeshySmartTopologyTopology(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{Model: "meshy-t2", Topology: "triangle"}) {
		if v, ok := got["topology"]; ok {
			t.Errorf("%s topology = %v, want it left out for smart topology", kind, v)
		}
	}

	_, err := meshyImagePayload(t, &GenerateRequest{Model: "meshy-t2", Topology: "quad"})
	if err == nil || !strings.Contains(err.Error(), "quad") {
		t.Errorf("expected quad rejection for smart topology, got %v", err)
	}
}

func TestMeshyUnknownTopology(t *testing.T) {
	_, err := meshyImagePayload(t, &GenerateRequest{Topology: "hex"})
	if err == nil || !strings.Contains(err.Error(), "topology") {
		t.Errorf("expected unknown-topology error, got %v", err)
	}
}

func TestMeshyPBR(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{PBR: true}) {
		if got["enable_pbr"] != true {
			t.Errorf("%s enable_pbr = %v, want true", kind, got["enable_pbr"])
		}
	}
}

func TestMeshyPose(t *testing.T) {
	for _, model := range []string{"latest", "meshy-t2.5"} {
		for kind, got := range meshyPayloads(t, GenerateRequest{Model: model, Pose: "a-pose"}) {
			if got["pose_mode"] != "a-pose" {
				t.Errorf("%s %s pose_mode = %v, want a-pose", kind, model, got["pose_mode"])
			}
		}
	}
}

func TestMeshyUnknownPose(t *testing.T) {
	_, err := meshyImagePayload(t, &GenerateRequest{Pose: "star"})
	if err == nil || !strings.Contains(err.Error(), "pose") {
		t.Errorf("expected unknown-pose error, got %v", err)
	}
}

func TestMeshyReportsSubmittedTaskIDs(t *testing.T) {
	for name, req := range map[string]*GenerateRequest{
		"image": {InputImage: []byte("x"), InputMIME: "image/png"},
		"text":  {Prompt: "a crate"},
	} {
		s := newMeshyStub(t, name+"-1")
		var ids []string
		req.APIKey = "k"
		req.OnSubmit = func(id string) { ids = append(ids, id) }
		if _, err := s.meshy().Generate(context.Background(), req); err != nil {
			t.Fatalf("%s Generate: %v", name, err)
		}
		if want := []string{name + "-1"}; !reflect.DeepEqual(ids, want) {
			t.Errorf("%s ids = %v, want %v", name, ids, want)
		}
	}
}

func TestMeshy75IsAStandardModel(t *testing.T) {
	for kind, got := range meshyPayloads(t, GenerateRequest{Model: "meshy-7.5", FaceCount: 25000, FaceCountSet: true}) {
		if got["ai_model"] != "meshy-7.5" {
			t.Errorf("%s ai_model = %v, want meshy-7.5", kind, got["ai_model"])
		}
		if v, ok := got["model_type"]; ok {
			t.Errorf("%s model_type = %v, want it left out", kind, v)
		}
		if got["should_remesh"] != true || got["target_polycount"] != float64(25000) {
			t.Errorf("%s should_remesh = %v, target_polycount = %v, want true, 25000",
				kind, got["should_remesh"], got["target_polycount"])
		}
	}
}

// meshyV2Params lists the create parameters that Meshy's v2 OpenAPI spec
// defines, less the deprecated Text to 3D ones. v2 returns 400
// parameter_unknown for any other key.
var meshyV2Params = map[string][]string{
	"image": {"add_low_poly", "ai_model", "auto_polycount", "auto_size", "decimation_mode", "enable_pbr",
		"geometry_resolution", "image_enhancement", "image_url", "input_task_id", "low_poly_detail",
		"low_poly_target_formats", "moderation", "multi_view_thumbnails", "origin_at", "pose_mode",
		"remove_lighting", "save_pre_remeshed_model", "should_remesh", "should_texture", "target_formats",
		"target_polycount", "texture_image_url", "texture_model", "texture_prompt", "texture_resolution",
		"thumbnail_resolution", "topology"},
	"text": {"add_low_poly", "ai_model", "alpha_thumbnail", "auto_size", "decimation_mode", "enable_pbr",
		"geometry_resolution", "low_poly_detail", "low_poly_target_formats", "moderation", "origin_at",
		"pose_mode", "prompt", "remove_lighting", "should_remesh", "should_texture", "target_formats",
		"target_polycount", "texture_image_url", "texture_model", "texture_prompt", "texture_resolution",
		"thumbnail_resolution", "topology"},
	"rig":     {"animation_type", "height_meters", "include_fingers", "input_task_id", "model_url", "skeleton_template"},
	"animate": {"action_id", "action_ids", "motion_task_id", "post_process", "rig_task_id"},
}

func checkMeshyV2Params(t *testing.T, endpoint string, body map[string]any) {
	t.Helper()
	known := map[string]bool{}
	for _, name := range meshyV2Params[endpoint] {
		known[name] = true
	}
	for key := range body {
		if !known[key] {
			t.Errorf("%s sends %q, which Meshy API v2 does not define", endpoint, key)
		}
	}
}

func TestMeshySendsOnlyV2Params(t *testing.T) {
	for _, req := range []GenerateRequest{
		{},
		{FaceCount: 25000, FaceCountSet: true, Topology: "quad", Pose: "t-pose", PBR: true},
		{Model: "meshy-6-lite", FaceCount: 50000},
		{Model: "meshy-t2.5", FaceCount: 25000, FaceCountSet: true, Topology: "triangle", Pose: "a-pose"},
	} {
		for kind, body := range meshyPayloads(t, req) {
			checkMeshyV2Params(t, kind, body)
		}
	}
}
