package knowledge

import (
	"context"
	"testing"

	"github.com/MaxsysLab/herald/internal/embed"
)

// With one bucket every word collides, which is the worst case of what happens now
// and then with many.
func TestRetrieveIgnoresHashCollisions(t *testing.T) {
	r := &Retriever{Embedder: embed.FakeEmbedder{D: 1}, Store: NewMemStore()}
	if err := r.Index(context.Background(), []Passage{{ID: "p", Text: "street parking is free after six pm"}}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"hello": 0, "what is it there": 0, "is parking free": 1} {
		got, err := r.Retrieve(context.Background(), query, 4)
		if err != nil || len(got) != 1 {
			t.Fatalf("Retrieve(%q) = %d passages, %v", query, len(got), err)
		}
		if scored := got[0].Score > 0; scored != (want == 1) {
			t.Errorf("Retrieve(%q) score = %v, want a score: %v", query, got[0].Score, want == 1)
		}
	}
}
