package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMeshyRigRejectsUnknownSkeletonBeforeSubmit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected HTTP request to %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	m := &Meshy{BaseURL: server.URL, HTTPClient: server.Client()}
	_, err := m.Rig(context.Background(), &RigRequest{APIKey: "k", TaskID: "model", SkeletonTemplate: "typo"})
	if err == nil || !strings.Contains(err.Error(), "unknown skeleton template") {
		t.Fatalf("expected unknown skeleton error, got %v", err)
	}
}

func TestMeshyRigCheckRejectsMissingInputBeforeSubmit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected HTTP request to %s", r.URL.Path)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	m := &Meshy{BaseURL: server.URL, HTTPClient: server.Client()}
	for _, req := range []*RigCheckRequest{{APIKey: "k"}, {TaskID: "model"}} {
		if _, err := m.RigCheck(context.Background(), req); err == nil {
			t.Errorf("expected missing input error")
		}
	}
}

func TestMeshyRigCheckRejectsMissingOutput(t *testing.T) {
	pollInterval = time.Millisecond
	mux := http.NewServeMux()
	mux.HandleFunc("POST /openapi/v2/rigging/check", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, map[string]any{"id": "check", "status": "PENDING", "output": nil})
	})
	mux.HandleFunc("GET /openapi/v2/tasks/check", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"id": "check", "status": "SUCCEEDED", "output": nil})
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	m := &Meshy{BaseURL: server.URL, HTTPClient: server.Client()}
	if _, err := m.RigCheck(context.Background(), &RigCheckRequest{APIKey: "k", TaskID: "model"}); err == nil || !strings.Contains(err.Error(), "no result") {
		t.Errorf("expected missing output error, got %v", err)
	}
}
