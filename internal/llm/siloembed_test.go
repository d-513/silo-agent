package llm

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestSiloOSNamesTheEmbeddersModel holds the three places that name the Silo
// Embedder's model together: the alias its image serves, the default SiloOS
// gives the control plane, and that default's provider. A model renamed in
// one alone would leave a new machine with an embedding model nothing serves.
func TestSiloOSNamesTheEmbeddersModel(t *testing.T) {
	image, err := os.ReadFile("../../images/embed/Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile("../../images/os/rootfs/etc/containers/systemd/users/1000/silo.container")
	if err != nil {
		t.Fatal(err)
	}
	alias := regexp.MustCompile(`LLAMA_ARG_ALIAS=(\S+)`).FindSubmatch(image)
	def := regexp.MustCompile(`(?m)^Environment=SILO_DEFAULT_EMBEDDING_MODEL=(\S+)$`).FindSubmatch(unit)
	if alias == nil || def == nil {
		t.Fatalf("alias %q, default %q", alias, def)
	}
	provider, model, err := Parse(string(def[1]))
	if err != nil {
		t.Fatal(err)
	}
	if provider != SiloEmbed || model != string(alias[1]) {
		t.Fatalf("SiloOS's default is %s/%s, the image serves %q as %s", provider, model, alias[1], SiloEmbed)
	}
	if !regexp.MustCompile(`(?m)^Environment=SILO_DEFAULT_PROVIDERS__SILOEMBED__BASE_URL=http://siloembed:8080/v1$`).Match(unit) {
		t.Fatal("silo.container does not say where the embedder is")
	}
}

// TestSiloEmbedderLive asks a running silo-embed for real embeddings, through
// the provider as the control plane does. By hand, after `make embed-image`:
//
//	podman run --rm -d --name silo-embed-check -p 127.0.0.1:18089:8080 localhost/silo-embed:dev
//	SILO_EMBED_URL=http://127.0.0.1:18089/v1 go test ./internal/llm -run TestSiloEmbedderLive -v
//	podman rm -f silo-embed-check
func TestSiloEmbedderLive(t *testing.T) {
	base := os.Getenv("SILO_EMBED_URL")
	if base == "" {
		t.Skip("SILO_EMBED_URL not set")
	}
	c, err := New(SiloEmbed, Settings{"base_url": base})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	list, err := c.(ModelLister).ListModels(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("models %+v, %v", list, err)
	}
	model := list[0].ID
	docs := []string{
		"Kot użytkownika ma na imię Miso.",
		"Wdrożenia odbywają się w piątki.",
		"Der Server steht in Frankfurt und läuft mit Debian.",
		"The invoice for March was paid late.",
		"Die Rechnung für den Urlaub in Spanien ist noch offen.",
	}
	asks := []struct {
		q    string
		want int
	}{
		{"jak nazywa się kot?", 0}, {"what is the cat called", 0}, {"kiedy robimy deploy?", 1},
		{"Wo steht der Server?", 2}, {"which invoice was late?", 3}, {"offene Rechnung Urlaub", 4},
	}
	dv, err := c.(Embedder).Embed(ctx, model, docs)
	if err != nil {
		t.Fatal(err)
	}
	if len(dv[0]) != EmbedDims {
		t.Fatalf("width %d", len(dv[0]))
	}
	dot := func(a, b []float32) (s float32) {
		for i := range a {
			s += a[i] * b[i]
		}
		return s
	}
	for _, a := range asks {
		start := time.Now()
		qv, err := c.(Embedder).Embed(ctx, model, []string{a.q})
		if err != nil {
			t.Fatal(err)
		}
		best := 0
		for i := range dv {
			if dot(qv[0], dv[i]) > dot(qv[0], dv[best]) {
				best = i
			}
		}
		t.Logf("%-28q → %q (%s)", a.q, docs[best], time.Since(start).Round(time.Millisecond))
		if best != a.want {
			t.Errorf("%q found %q, want %q", a.q, docs[best], docs[a.want])
		}
	}
	// Longer than the server's context: sent cut, never refused.
	if _, err := c.(Embedder).Embed(ctx, model, []string{strings.Repeat("słowo ", 20000)}); err != nil {
		t.Fatalf("a long text: %v", err)
	}
}
