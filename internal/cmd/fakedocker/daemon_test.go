package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDeletionsMutateStateOrAreRefused(t *testing.T) {
	tests := []struct {
		name, method, path string
		status             int
		gone               string // an id or name absent from /system/df afterwards
		kept               string // still present afterwards
	}{
		{"running container", "DELETE", "/v1.47/containers/shop-web-1", http.StatusConflict, "", "/shop-web-1"},
		{"stopped container", "DELETE", "/v1.47/containers/shop-cache-1", http.StatusNoContent, "/shop-cache-1", ""},
		{"image used by a container", "DELETE", "/v1.47/images/postgres:16", http.StatusConflict, "", "postgres:16"},
		{"one tag of two", "DELETE", "/v1.47/images/shop/web:latest", http.StatusOK, "shop/web:latest", "shop/web:1.4.0"},
		{"unused image", "DELETE", "/v1.47/images/blog/app:2.0", http.StatusOK, "blog/app:2.0", ""},
		{"unknown image", "DELETE", "/v1.47/images/nope:1", http.StatusNotFound, "", ""},
		{"volume in use", "DELETE", "/v1.47/volumes/blog_db", http.StatusConflict, "", "blog_db"},
		{"unused volume", "DELETE", "/v1.47/volumes/shop_db_old", http.StatusNoContent, "shop_db_old", ""},
		{"build cache older than 100h", "POST", `/v1.47/build/prune?all=1&filters={"until":{"100h":true}}`, http.StatusOK, "composer install", "npm ci"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := newDaemon(demo, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			h := d.handler()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body)
			}
			if rec.Code >= 400 && !json.Valid(rec.Body.Bytes()) {
				t.Errorf("error body is not JSON: %s", rec.Body)
			}
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1.47/system/df", nil))
			df := rec.Body.String()
			if tt.gone != "" && strings.Contains(df, tt.gone) {
				t.Errorf("%q still in /system/df", tt.gone)
			}
			if tt.kept != "" && !strings.Contains(df, tt.kept) {
				t.Errorf("%q missing from /system/df", tt.kept)
			}
		})
	}
}

func TestInspectImageByTag(t *testing.T) {
	d, err := newDaemon(demo, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := d.handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1.47/images/shop/web:latest/json", nil))
	var got struct{ ID string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || !strings.HasPrefix(got.ID, "sha256:") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1.47/images/nope:1/json", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown image: status %d", rec.Code)
	}
}
