package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexanderwanyoike/ai-mesh/provider"
)

func TestRigOptionsAndCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	var submitted []map[string]any
	mux := http.NewServeMux()
	var serverURL string
	raw, err := os.ReadFile("testdata/meshy-v2-rig-flow.json")
	if err != nil {
		t.Fatal(err)
	}
	// Task objects follow the documented v2 API examples, with local file URLs.
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	respond := func(w http.ResponseWriter, status int, name string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(bytes.ReplaceAll(fixtures[name], []byte("http://fixture.invalid"), []byte(serverURL)))
	}
	create := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode %s request: %v", name, err)
			}
			submitted = append(submitted, payload)
			respond(w, http.StatusAccepted, name)
		}
	}
	mux.HandleFunc("POST /openapi/v2/rigging", create("rig_create"))
	mux.HandleFunc("GET /openapi/v2/tasks/rig-v2", func(w http.ResponseWriter, r *http.Request) {
		respond(w, http.StatusOK, "rig_done")
	})
	mux.HandleFunc("GET /rigged.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("RIGGED"))
	})
	mux.HandleFunc("POST /openapi/v2/animations", create("animate_create"))
	mux.HandleFunc("GET /openapi/v2/tasks/anim-v2", func(w http.ResponseWriter, r *http.Request) {
		respond(w, http.StatusOK, "animate_done")
	})
	mux.HandleFunc("GET /animated.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ANIMATED"))
	})
	mux.HandleFunc("POST /openapi/v2/rigging/check", create("check_create"))
	mux.HandleFunc("GET /openapi/v2/tasks/check-v2", func(w http.ResponseWriter, r *http.Request) {
		respond(w, http.StatusOK, "check_done")
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected authorization header for %s", r.URL.Path)
		}
		mux.ServeHTTP(w, r)
	}))
	defer server.Close()
	serverURL = server.URL

	original := provider.Get("meshy")
	provider.Register(&provider.Meshy{BaseURL: server.URL, HTTPClient: server.Client()})
	t.Cleanup(func() { provider.Register(original) })
	var out, progress bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&progress)
	t.Cleanup(func() {
		rootCmd.SetOut(os.Stdout)
		rootCmd.SetErr(os.Stderr)
		rootCmd.SetArgs(nil)
		apiKey = ""
		rigSkeleton = "mixamo"
		rigFingers = false
		rigOutput = "rigged.glb"
		animateOutput = "animated.glb"
		animateActions = nil
	})
	file := filepath.Join(t.TempDir(), "rigged.glb")
	rootCmd.SetArgs([]string{"rig", "model-1", "--skeleton", "ue5_mannequin", "--fingers", "--api-key", "test-key", "-o", file})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rig: %v", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "RIGGED" {
		t.Fatalf("rigged file: %q, %v", data, err)
	}
	if want := map[string]any{"input_task_id": "model-1", "height_meters": 1.7, "skeleton_template": "ue5_mannequin", "include_fingers": true}; len(submitted) != 1 || !reflect.DeepEqual(submitted[0], want) {
		t.Fatalf("rig request: %v, want %v", submitted, want)
	}
	const prefix = "Submitted meshy rig job "
	_, hint, found := strings.Cut(progress.String(), prefix)
	rigID, _, _ := strings.Cut(hint, ".")
	if !found || rigID != "rig-v2" {
		t.Fatalf("missing rig task id in progress output: %q", progress.String())
	}
	out.Reset()
	rootCmd.SetArgs([]string{"rig", "check", "model-1", "--api-key", "test-key"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rig check: %v", err)
	}
	if len(submitted) != 2 || !reflect.DeepEqual(submitted[1], map[string]any{"input_task_id": "model-1"}) {
		t.Fatalf("rig check request: %v", submitted)
	}
	var result struct {
		Riggable      bool   `json:"riggable"`
		Animatable    bool   `json:"animatable"`
		AnimationType string `json:"animation_type"`
		Reasons       []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"reasons"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("check result JSON: %s: %v", out.String(), err)
	}
	if result.Riggable || result.Animatable || result.AnimationType != "biped" || len(result.Reasons) != 1 || result.Reasons[0].Code != "limbs_not_separated" || result.Reasons[0].Message != "Separate the limbs." {
		t.Fatalf("check result: %+v", result)
	}

	animated := filepath.Join(t.TempDir(), "animated.glb")
	rootCmd.SetArgs([]string{"animate", rigID, "--action", "14", "--api-key", "test-key", "-o", animated})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("animate: %v", err)
	}
	if len(submitted) != 3 || !reflect.DeepEqual(submitted[2], map[string]any{"rig_task_id": "rig-v2", "action_id": float64(14)}) {
		t.Fatalf("animate request: %v", submitted)
	}
	if data, err := os.ReadFile(animated); err != nil || string(data) != "ANIMATED" {
		t.Fatalf("animated file: %q, %v", data, err)
	}
}
