package grade

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeEngine struct {
	mu      sync.Mutex
	labels  []map[string]string
	filters []string
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/containers/create"):
		var config ContainerConfig
		_ = json.NewDecoder(r.Body).Decode(&config)
		f.labels = append(f.labels, config.Labels)
		_, _ = w.Write([]byte(`{"Id":"c1"}`))
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/containers/json"):
		f.filters = append(f.filters, r.URL.Query().Get("filters"))
		_, _ = w.Write([]byte(`[]`))
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeEngine) RoundTrip(r *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	f.ServeHTTP(recorder, r)
	return recorder.Result(), nil
}

func fakeDocker(origin string) (*Docker, *fakeEngine) {
	engine := &fakeEngine{}
	return &Docker{Origin: origin, client: &http.Client{Transport: engine}}, engine
}

func TestOrphanSweepOnlyTargetsServerContainers(t *testing.T) {
	docker, engine := fakeDocker(ServerOrigin)
	if _, err := docker.RemoveOrphans(context.Background()); err != nil {
		t.Fatal(err)
	}
	var filters map[string][]string
	if err := json.Unmarshal([]byte(engine.filters[0]), &filters); err != nil {
		t.Fatal(err)
	}
	want := OriginLabel + "=" + ServerOrigin
	if !strings.Contains(strings.Join(filters["label"], ","), want) {
		t.Fatalf("sweep filters %v lack %s, so pack validate and calibrate containers would be removed", filters, want)
	}
}

func TestContainersCarryTheDockerOrigin(t *testing.T) {
	labels := map[string]string{JobLabel: "job-1"}
	server, serverEngine := fakeDocker(ServerOrigin)
	pack, packEngine := fakeDocker("")
	for _, docker := range []*Docker{server, pack} {
		if _, err := docker.create(context.Background(), ContainerConfig{Image: "x", Labels: labels}); err != nil {
			t.Fatal(err)
		}
	}
	if got := serverEngine.labels[0]; got[OriginLabel] != ServerOrigin || got[JobLabel] != "job-1" {
		t.Fatalf("server container labels %v", got)
	}
	if got := packEngine.labels[0]; got[OriginLabel] != "" || got[JobLabel] != "job-1" {
		t.Fatalf("pack command container labels %v", got)
	}
	if _, tagged := labels[OriginLabel]; tagged {
		t.Fatal("caller's label map was mutated")
	}
}
