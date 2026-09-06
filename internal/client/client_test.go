package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const testOrganizationID = "0198a118-073f-79e4-9ca4-0c1c2501c031"

func TestNewRejectsInsecureEndpoint(t *testing.T) {
	_, err := New(Config{
		Endpoint:         "http://127.0.0.1:8080",
		APIKey:           "hc_test_secret",
		OrganizationID:   testOrganizationID,
		OperationTimeout: time.Second,
	})
	if err == nil {
		t.Fatal("expected insecure endpoint to be rejected")
	}
}

func TestCreateAndWaitReady(t *testing.T) {
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer hc_test_secret" {
			t.Errorf("unexpected authorization header")
		}
		if r.URL.Path != "/api/v1/organizations/"+testOrganizationID+"/flash/services" &&
			r.URL.Path != "/api/v1/organizations/"+testOrganizationID+"/flash/services/service-1" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		state := "provisioning"
		if r.Method == http.MethodGet && reads.Add(1) > 1 {
			state = "ready"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(Service{
			ID: "service-1", OrganizationID: testOrganizationID, ProjectID: "project-1",
			Provider: "flash", Name: "game", State: state, Spec: json.RawMessage(`{}`),
			Status: json.RawMessage(`{}`),
		})
	}))
	defer server.Close()

	api, err := New(Config{
		Endpoint:          server.URL,
		APIKey:            "hc_test_secret",
		OrganizationID:    testOrganizationID,
		AllowInsecureHTTP: true,
		OperationTimeout:  time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	api.pollInterval = time.Millisecond
	created, err := api.Create(context.Background(), KindFlash, CreateRequest{
		ProjectID: "project-1", Name: "game", Spec: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ready, err := api.WaitReady(context.Background(), KindFlash, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ready.State != "ready" {
		t.Fatalf("expected ready, got %q", ready.State)
	}
}

func TestDeleteUsesExpectedMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE, got %s", r.Method)
		}
		_ = json.NewEncoder(w).Encode(Service{
			ID: "bucket-1", OrganizationID: testOrganizationID, ProjectID: "project-1",
			Provider: "syouyu", Name: "assets", State: "deleting", Spec: json.RawMessage(`{}`),
			Status: json.RawMessage(`{}`),
		})
	}))
	defer server.Close()
	api, err := New(Config{
		Endpoint: server.URL, APIKey: "hc_test_secret", OrganizationID: testOrganizationID,
		AllowInsecureHTTP: true, OperationTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := api.Delete(context.Background(), KindSyouyu, "bucket-1"); err != nil {
		t.Fatal(err)
	}
}

func TestGetRetriesTransientAPIResponses(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"retry"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(Service{
			ID: "service-1", OrganizationID: testOrganizationID, ProjectID: "project-1",
			Provider: "flow", Name: "conference", State: "ready", Spec: json.RawMessage(`{}`),
			Status: json.RawMessage(`{}`),
		})
	}))
	defer server.Close()
	api, err := New(Config{
		Endpoint: server.URL, APIKey: "hc_test_secret", OrganizationID: testOrganizationID,
		AllowInsecureHTTP: true, OperationTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	service, err := api.Get(context.Background(), KindFlow, "service-1")
	if err != nil {
		t.Fatal(err)
	}
	if service.State != "ready" || requests.Load() != 3 {
		t.Fatalf("expected third request to succeed, state=%s requests=%d", service.State, requests.Load())
	}
}
