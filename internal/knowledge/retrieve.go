package knowledge

import (
	"cmp"
	"context"
	"slices"

	"github.com/MaxsysLab/herald/internal/embed"
)

// Retriever embeds a query and searches a VectorStore for grounding passages.
type Retriever struct {
	Embedder embed.Embedder
	Store    VectorStore
}

// Index embeds and adds raw text chunks to the store in one step. Each chunk keeps
// its source label for later citation.
func (r *Retriever) Index(ctx context.Context, chunks []Passage) error {
	if len(chunks) == 0 {
		return nil
	}
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Text
	}
	vecs, err := r.Embedder.Embed(ctx, texts)
	if err != nil {
		return err
	}
	for i := range chunks {
		chunks[i].Vector = vecs[i]
	}
	return r.Store.Add(ctx, chunks)
}

// wordMatcher is implemented by an embedder that knows only words, such as the
// offline stand-in.
type wordMatcher interface {
	SharesWord(a, b string) bool
}

// Retrieve returns the top-k passages most similar to query.
func (r *Retriever) Retrieve(ctx context.Context, query string, k int) ([]Scored, error) {
	vecs, err := r.Embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vecs) == 0 {
		return nil, nil
	}
	found, err := r.Store.Search(ctx, vecs[0], k)
	words, ok := r.Embedder.(wordMatcher)
	if err != nil || !ok {
		return found, err
	}
	for i := range found {
		if !words.SharesWord(query, found[i].Passage.Text) {
			found[i].Score = 0
		}
	}
	slices.SortStableFunc(found, func(a, b Scored) int { return cmp.Compare(b.Score, a.Score) })
	return found, nil
}
