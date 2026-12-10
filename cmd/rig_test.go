package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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
	mux.HandleFunc("POST /openapi/v2/rigging", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode rig request: %v", err)
		}
		submitted = append(submitted, payload)
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]any{"id": "rig-v2", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/rig-v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"status": "SUCCEEDED", "output": map[string]any{"rigged_character_glb_url": serverURL + "/rigged.glb"}})
	})
	mux.HandleFunc("GET /rigged.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("RIGGED"))
	})
	mux.HandleFunc("POST /openapi/v2/animations", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode animation request: %v", err)
		}
		submitted = append(submitted, payload)
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]any{"id": "anim-v2", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/anim-v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"status": "SUCCEEDED", "output": map[string]any{"animation_glb_url": serverURL + "/animated.glb"}})
	})
	mux.HandleFunc("GET /animated.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ANIMATED"))
	})
	mux.HandleFunc("POST /openapi/v2/rigging/check", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode rig check request: %v", err)
		}
		submitted = append(submitted, payload)
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]any{"id": "check-v2", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/check-v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"status": "SUCCEEDED",
			"output": map[string]any{
				"riggable": false, "animatable": false, "animation_type": "biped",
				"reasons": []map[string]string{{"code": "limbs_not_separated", "message": "Separate the limbs."}},
			},
		})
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
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	t.Cleanup(func() {
		rootCmd.SetOut(os.Stdout)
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
	rootCmd.SetArgs([]string{"animate", "rig-v2", "--action", "14", "--api-key", "test-key", "-o", animated})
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
