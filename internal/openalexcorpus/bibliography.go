package openalexcorpus

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// WorkIdentity holds the authoritative catalog identifiers for one paper.
type WorkIdentity struct {
	OpenAlexID string
	DOI        string
	ArxivID    string
}

// Bibliography contains optional metadata from the locally indexed work.
type Bibliography struct {
	OpenAlexID      string `json:"openalex_id"`
	PublicationYear *int   `json:"publication_year,omitempty"`
	CitedByCount    *int   `json:"cited_by_count,omitempty"`
	Abstract        string `json:"abstract,omitempty"`
}

// Bibliographies returns results in input order, with nil for missing works.
// Explicit OpenAlex ID wins over DOI, which wins over the arXiv alias.
func (s *Store) Bibliographies(ctx context.Context, identities []WorkIdentity, abstract bool) ([]*Bibliography, error) {
	if !s.ensure(ctx) {
		return nil, ErrCorpusUnavailable
	}
	out := make([]*Bibliography, len(identities))
	batch := &pgx.Batch{}
	for i, id := range identities {
		if id == (WorkIdentity{}) {
			continue
		}
		batch.Queue(`
			SELECT openalex_id, publication_year, cited_by_count,
			       CASE WHEN $4 THEN record->'abstract_inverted_index' END
			FROM openalex_works
			WHERE openalex_id = COALESCE(
			  (SELECT openalex_id FROM openalex_works WHERE openalex_id = NULLIF($1, '')),
			  (SELECT openalex_id FROM openalex_works WHERE doi = NULLIF($2, '') ORDER BY openalex_id COLLATE "C" LIMIT 1),
			  (SELECT openalex_id FROM openalex_works WHERE arxiv_id = NULLIF($3, '') ORDER BY openalex_id COLLATE "C" LIMIT 1)
			)`, shortID(id.OpenAlexID), normalizeOpenAlexDOI(id.DOI), id.ArxivID, abstract).
			QueryRow(func(row pgx.Row) error {
				var bib Bibliography
				var inverted json.RawMessage
				err := row.Scan(&bib.OpenAlexID, &bib.PublicationYear, &bib.CitedByCount, &inverted)
				if isNoRows(err) {
					return nil
				}
				if err != nil {
					return err
				}
				var words map[string][]int
				if len(inverted) != 0 && json.Unmarshal(inverted, &words) == nil {
					bib.Abstract = ReconstructAbstract(words)
				}
				out[i] = &bib
				return nil
			})
	}
	if batch.Len() != 0 {
		if err := s.pool.SendBatch(ctx, batch).Close(); err != nil {
			return nil, fmt.Errorf("openalexcorpus: get catalog bibliography: %w", err)
		}
	}
	return out, nil
}
