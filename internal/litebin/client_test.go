package litebin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientFlow(t *testing.T) {
	var deployedImage string
	var deployedMem, deployedCPU float64
	var composeBody string
	var composeMem, composeCPU string
	mux := http.NewServeMux()
	mux.HandleFunc("/meta", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Meta{Domain: "example.test", Version: "v1"})
	})
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(Whoami{Kind: "token", Scope: ptr("admin")})
	})
	mux.HandleFunc("/deploy", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		deployedImage, _ = body["image"].(string)
		deployedMem, _ = body["memory_limit_mb"].(float64)
		deployedCPU, _ = body["cpu_limit"].(float64)
		_ = json.NewEncoder(w).Encode(DeployResult{Status: "deploying", ProjectID: "bench-go", URL: ptr("https://bench-go.example.test")})
	})
	mux.HandleFunc("/deploy/compose", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		composeBody = r.FormValue("project_id")
		composeMem = r.FormValue("memory_limit_mb")
		composeCPU = r.FormValue("cpu_limit")
		_ = json.NewEncoder(w).Encode(DeployResult{Status: "deploying", ProjectID: composeBody})
	})
	mux.HandleFunc("/projects/bench-go", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Project{ID: "bench-go", Status: "running"})
	})
	mux.HandleFunc("/projects/bench-go-mysql", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(Project{ID: "bench-go-mysql", Status: "running"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := New(srv.URL, "tok", false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	meta, who, err := c.Validate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Domain != "example.test" || !who.HasAdmin() {
		t.Fatalf("unexpected validate response: %+v %+v", meta, who)
	}
	res, err := c.DeployImage(ctx, "bench-go", "img:go", 8080)
	if err != nil {
		t.Fatal(err)
	}
	if deployedImage != "img:go" || res.ProjectID != "bench-go" {
		t.Fatalf("deploy response: %+v image=%q", res, deployedImage)
	}
	if deployedMem != 0 || deployedCPU != 0 {
		t.Fatalf("deploy limits = %v MB / %v cpu, want unlimited (0/0)", deployedMem, deployedCPU)
	}
	if _, err := c.DeployCompose(ctx, "bench-go-mysql", "services:\n  app:\n    image: x\n"); err != nil {
		t.Fatal(err)
	}
	if composeBody != "bench-go-mysql" {
		t.Fatalf("compose project = %q", composeBody)
	}
	if composeMem != "0" || composeCPU != "0" {
		t.Fatalf("compose limits = %q MB / %q cpu, want unlimited (0/0)", composeMem, composeCPU)
	}
	p, err := c.WaitRunning(ctx, "bench-go", 2e9)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "running" {
		t.Fatalf("status = %q", p.Status)
	}
	if err := c.DeleteProject(ctx, "bench-go-mysql"); err != nil {
		t.Fatal(err)
	}
	if got := c.URL(meta, p); !strings.Contains(got, "bench-go.example.test") {
		t.Fatalf("url = %q", got)
	}
}

func TestDevicePairing(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/device/start", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("pairing start should not send Authorization, got %q", got)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["client_name"] != "litebenchy TUI" || body["scope"] != "admin" {
			t.Errorf("pairing start body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(PairingStart{
			DeviceCode: "dc-1", UserCode: "L8B-ABC123",
			VerificationURL: "/connect", ExpiresIn: 600, Interval: 1,
		})
	})
	mux.HandleFunc("/auth/device/token", func(w http.ResponseWriter, r *http.Request) {
		polls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["device_code"] != "dc-1" {
			t.Errorf("poll body = %#v", body)
		}
		if polls == 1 {
			_ = json.NewEncoder(w).Encode(PairingPoll{Status: "pending"})
			return
		}
		_ = json.NewEncoder(w).Encode(PairingPoll{Status: "ok", Token: "tok-paired", Scope: "admin"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := New(srv.URL, "", false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	start, err := c.StartPairing(ctx, "litebenchy TUI", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := start.ApprovalURL(c.BaseURL), c.BaseURL+"/connect?code=L8B-ABC123"; got != want {
		t.Fatalf("approval URL = %q, want %q", got, want)
	}
	p, err := c.PollPairing(ctx, start.DeviceCode)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "pending" {
		t.Fatalf("first poll = %q", p.Status)
	}
	p, err = c.PollPairing(ctx, start.DeviceCode)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "ok" || p.Token != "tok-paired" || p.Scope != "admin" {
		t.Fatalf("second poll = %+v", p)
	}
}

func TestProjectURL(t *testing.T) {
	meta := Meta{Domain: "example.test"}
	if got := ProjectURL(meta, Project{ID: "app"}); got != "https://app.example.test" {
		t.Fatalf("subdomain URL = %q", got)
	}
	if got := ProjectURL(meta, Project{ID: "app", CustomDomain: ptr("custom.test")}); got != "https://custom.test" {
		t.Fatalf("custom URL = %q", got)
	}
	if got := ProjectURL(meta, Project{ID: "app", CustomDomain: ptr("http://plain.test")}); got != "http://plain.test" {
		t.Fatalf("absolute custom URL = %q", got)
	}
}

func ptr[T any](v T) *T { return &v }
