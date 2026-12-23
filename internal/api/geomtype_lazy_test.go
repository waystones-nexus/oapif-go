package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/waystones/oapif-go/internal/api"
	"github.com/waystones/oapif-go/internal/config"
)

// staleSidecarFetcher returns a sidecar that, like the Demo's from 2026-12-19,
// says "polygon" although the GeoParquet footer says otherwise.
func staleSidecarFetcher(_ context.Context, _, _ string) (*config.MetaSidecar, error) {
	return &config.MetaSidecar{Version: 1, GeometryType: "polygon", GeomColumn: "geometry"}, nil
}

// newLazyServer builds the Cloud setup: no collections at startup, configured by the
// first request's header, with the geometry type corrected from the footer afterwards.
func newLazyServer(t *testing.T, store *mockStore) *httptest.Server {
	t.Helper()
	cfg := &config.Config{ServerURL: "http://localhost", S3Bucket: "b"}
	dbReady := make(chan struct{})
	close(dbReady)
	h := api.NewHandler(cfg, dbReady, time.Now())
	h.SetQuerier(store)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /collections", h.Collections)
	mux.HandleFunc("GET /collections/{collectionId}", h.Collection)
	return httptest.NewServer(api.LazyInitMiddleware(cfg, nil, staleSidecarFetcher, mux))
}

func getWithConfig(t *testing.T, srv *httptest.Server, path string) map[string]interface{} {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+path, nil)
	req.Header.Set("X-Waystones-OapifGo-B64", validB64)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d", path, resp.StatusCode)
	}
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("GET %s: decode: %v", path, err)
	}
	return out
}

func TestLazyInit_GeomTypeCorrectedFromFooter(t *testing.T) {
	store := &mockStore{geomTypes: map[string]string{"test": "point"}}
	srv := newLazyServer(t, store)
	defer srv.Close()

	got := getWithConfig(t, srv, "/collections/test")
	if got["geometry_type"] != "point" {
		t.Errorf("geometry_type: got %v, want point (sidecar said polygon)", got["geometry_type"])
	}
}

func TestLazyInit_GeomTypeCorrectedInCollectionList(t *testing.T) {
	store := &mockStore{geomTypes: map[string]string{"test": "line"}}
	srv := newLazyServer(t, store)
	defer srv.Close()

	list := getWithConfig(t, srv, "/collections")
	cols, _ := list["collections"].([]interface{})
	if len(cols) != 1 {
		t.Fatalf("expected 1 collection, got %d", len(cols))
	}
	if gt := cols[0].(map[string]interface{})["geometry_type"]; gt != "line" {
		t.Errorf("geometry_type: got %v, want line", gt)
	}
}

func TestLazyInit_GeomTypeCheckedOnce(t *testing.T) {
	store := &mockStore{geomTypes: map[string]string{"test": "point"}}
	srv := newLazyServer(t, store)
	defer srv.Close()

	getWithConfig(t, srv, "/collections/test")
	getWithConfig(t, srv, "/collections/test")
	getWithConfig(t, srv, "/collections")
	if n := store.detectCalls["test"]; n != 1 {
		t.Errorf("DetectGeomType calls: got %d, want 1", n)
	}
}
