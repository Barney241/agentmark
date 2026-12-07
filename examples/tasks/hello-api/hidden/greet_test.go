package helloapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/helloapi"
)

func requestGreeting(t *testing.T, method, target string) (*httptest.ResponseRecorder, map[string]string) {
	t.Helper()
	rec := httptest.NewRecorder()
	helloapi.NewHandler().ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	body := map[string]string{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

func TestGreetByName(t *testing.T) {
	rec, body := requestGreeting(t, http.MethodGet, "/greet?name=Ada")
	if rec.Code != http.StatusOK || body["message"] != "hello, Ada" {
		t.Fatalf("status=%d body=%v", rec.Code, body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content type = %q", got)
	}
}

func TestGreetTrimsName(t *testing.T) {
	_, body := requestGreeting(t, http.MethodGet, "/greet?name=%20%20Grace%20")
	if body["message"] != "hello, Grace" {
		t.Fatalf("body=%v", body)
	}
}

func TestGreetRequiresName(t *testing.T) {
	for _, target := range []string{"/greet", "/greet?name=%20"} {
		rec, body := requestGreeting(t, http.MethodGet, target)
		if rec.Code != http.StatusBadRequest || body["error"] != "name is required" {
			t.Fatalf("%s: status=%d body=%v", target, rec.Code, body)
		}
	}
}

func TestGreetRejectsOtherMethods(t *testing.T) {
	rec, _ := requestGreeting(t, http.MethodPost, "/greet?name=Ada")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d", rec.Code)
	}
}

func TestHealthStillWorks(t *testing.T) {
	rec, body := requestGreeting(t, http.MethodGet, "/health")
	if rec.Code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("status=%d body=%v", rec.Code, body)
	}
}
