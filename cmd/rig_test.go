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
	t.Setenv("HOME", t.TempDir())
	var submitted []map[string]interface{}
	mux := http.NewServeMux()
	var serverURL string
	mux.HandleFunc("POST /openapi/v2/rigging", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode rig request: %v", err)
		}
		submitted = append(submitted, payload)
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]interface{}{"id": "rig-v2", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/rig-v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "SUCCEEDED", "output": map[string]interface{}{"rigged_character_glb_url": serverURL + "/rigged.glb"}})
	})
	mux.HandleFunc("GET /rigged.glb", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("RIGGED"))
	})
	mux.HandleFunc("POST /openapi/v2/rigging/check", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode rig check request: %v", err)
		}
		submitted = append(submitted, payload)
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]interface{}{"id": "check-v2", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/check-v2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "SUCCEEDED",
			"output": map[string]interface{}{
				"riggable": false, "animatable": false, "animation_type": "biped",
				"reasons": []map[string]string{{"code": "limbs_not_separated", "message": "Separate the limbs."}},
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	serverURL = server.URL

	original := provider.Get("meshy")
	provider.Register(&provider.Meshy{BaseURL: server.URL, HTTPClient: server.Client()})
	t.Cleanup(func() { provider.Register(original) })
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	t.Cleanup(func() { rootCmd.SetOut(os.Stdout); rootCmd.SetArgs(nil) })
	file := filepath.Join(t.TempDir(), "rigged.glb")
	rootCmd.SetArgs([]string{"rig", "model-1", "--skeleton", "ue5_mannequin", "--fingers", "--api-key", "test-key", "-o", file})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rig: %v", err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "RIGGED" {
		t.Fatalf("rigged file: %q, %v", data, err)
	}
	if want := map[string]interface{}{"input_task_id": "model-1", "height_meters": 1.7, "skeleton_template": "ue5_mannequin", "include_fingers": true}; len(submitted) != 1 || !reflect.DeepEqual(submitted[0], want) {
		t.Fatalf("rig request: %v, want %v", submitted, want)
	}
	out.Reset()
	rootCmd.SetArgs([]string{"rig", "check", "model-1", "--api-key", "test-key"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rig check: %v", err)
	}
	if len(submitted) != 2 || !reflect.DeepEqual(submitted[1], map[string]interface{}{"input_task_id": "model-1"}) {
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
}
