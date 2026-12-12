package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeProvider_OllamaAndOpenAICompatible(t *testing.T) {
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"llava:7b"},{"name":"qwen2.5vl:7b"}]}`))
	}))
	defer ollamaSrv.Close()

	res := ProbeProvider(context.Background(), "ollama", ollamaSrv.URL, "")
	if !res.OK || len(res.Models) != 2 || res.Models[0] != "llava:7b" {
		t.Fatalf("unexpected ollama probe result: %+v", res)
	}

	lmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer tok-1" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen2-vl-7b-instruct"}]}`))
	}))
	defer lmSrv.Close()

	res2 := ProbeProvider(context.Background(), "lmstudio", lmSrv.URL+"/v1", "tok-1")
	if !res2.OK || len(res2.Models) != 1 || res2.Models[0] != "qwen2-vl-7b-instruct" {
		t.Fatalf("unexpected lmstudio probe result: %+v", res2)
	}

	if got := NormalizeProvider("llama.cpp"); got != "llamacpp" {
		t.Errorf("NormalizeProvider(llama.cpp) = %q, want llamacpp", got)
	}
}
