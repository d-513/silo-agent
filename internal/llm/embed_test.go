package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAICompatEmbed(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		vec := make([]float64, EmbedDims)
		vec[0] = 1
		// Out of order on purpose: the client must place by index.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"object": "embedding", "index": 1, "embedding": vec},
				{"object": "embedding", "index": 0, "embedding": make([]float64, EmbedDims)},
			},
		})
	}))
	defer srv.Close()
	c, err := New("openai", Settings{"api_key": "k", "base_url": srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	e, ok := c.(Embedder)
	if !ok {
		t.Fatal("openai client is not an Embedder")
	}
	out, err := e.Embed(context.Background(), "text-embedding-3-small", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[1][0] != 1 || out[0][0] != 0 {
		t.Fatalf("vectors misplaced: %v", [][]float32{out[0][:1], out[1][:1]})
	}
	if got["model"] != "text-embedding-3-small" || got["dimensions"] != float64(EmbedDims) {
		t.Fatalf("request %v", got)
	}
}

// embedServer answers every input with a vector of width wide whose first
// value is 1, and keeps the last request.
func embedServer(t *testing.T, wide int, got *map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "granite-97m"}}})
			return
		}
		_ = json.NewDecoder(r.Body).Decode(got)
		vec := make([]float64, wide)
		if wide > 0 {
			vec[0] = 1
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []map[string]any{
			{"object": "embedding", "index": 0, "embedding": vec},
		}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestEmbedPadsANarrowerModel: the column is EmbedDims wide, and a model
// with fewer dimensions is stored with zeros after its own, which leaves
// every distance between two of its vectors as it was. A wider one cannot
// be stored.
func TestEmbedPadsANarrowerModel(t *testing.T) {
	var got map[string]any
	c, _ := New("openai", Settings{"api_key": "k", "base_url": embedServer(t, 384, &got).URL})
	out, err := c.(Embedder).Embed(context.Background(), "m", []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out[0]) != EmbedDims || out[0][0] != 1 || out[0][383] != 0 || out[0][EmbedDims-1] != 0 {
		t.Fatalf("width %d, first %v", len(out[0]), out[0][0])
	}
	c, _ = New("openai", Settings{"api_key": "k", "base_url": embedServer(t, EmbedDims+1, &got).URL})
	if _, err := c.(Embedder).Embed(context.Background(), "m", []string{"a"}); err == nil {
		t.Fatal("a vector wider than the column must fail")
	}
	c, _ = New("openai", Settings{"api_key": "k", "base_url": embedServer(t, 0, &got).URL})
	if _, err := c.(Embedder).Embed(context.Background(), "m", []string{"a"}); err == nil {
		t.Fatal("an empty vector must fail")
	}
}

// TestSelfHostedEmbedAsksForNoWidth: a self-hosted server is asked for the
// model's own width (llama.cpp ignores `dimensions`, others refuse one the
// model cannot give), and the Silo Embedder serves embeddings alone.
func TestSelfHostedEmbedAsksForNoWidth(t *testing.T) {
	for _, id := range []string{Local, SiloEmbed} {
		var got map[string]any
		c, err := New(id, Settings{"base_url": embedServer(t, 384, &got).URL})
		if err != nil {
			t.Fatal(err)
		}
		out, err := c.(Embedder).Embed(context.Background(), "granite-97m", []string{"a"})
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if len(out[0]) != EmbedDims {
			t.Fatalf("%s: width %d", id, len(out[0]))
		}
		if _, sent := got["dimensions"]; sent {
			t.Fatalf("%s: asked for a width: %v", id, got)
		}
	}
	var got map[string]any
	c, _ := New(SiloEmbed, Settings{"base_url": embedServer(t, 384, &got).URL})
	// Its server refuses an input past its context, so a long text is cut.
	if _, err := c.(Embedder).Embed(context.Background(), "granite-97m", []string{strings.Repeat("ż", 3*embedMaxRunes)}); err != nil {
		t.Fatal(err)
	}
	if sent := got["input"].([]any)[0].(string); len([]rune(sent)) != embedMaxRunes {
		t.Fatalf("sent %d runes", len([]rune(sent)))
	}
	if _, err := c.Complete(context.Background(), Request{Model: "granite-97m"}); err == nil {
		t.Fatal("the embedder wrote text")
	}
	list, err := c.(ModelLister).ListModels(context.Background())
	if err != nil || len(list) != 1 || list[0].Kind != KindEmbedding {
		t.Fatalf("models %+v, %v", list, err)
	}
}
