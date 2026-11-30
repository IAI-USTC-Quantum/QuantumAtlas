package routes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperassets"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/registry"
)

// registeredArxivVersions reports catalog evidence without acquiring or
// probing an object. One immutable source can also be bound to an imported
// edition whose version differs from the source record's original label.
func registeredArxivVersions(ctx context.Context, catalog paperCatalog, d *registry.PaperDetail, requested int) ([]int, error) {
	versions := make(map[int]struct{})
	for _, asset := range d.Assets {
		if asset.Source == "arxiv" && asset.ArxivVersion > 0 {
			versions[asset.ArxivVersion] = struct{}{}
		}
	}
	if canonical, ok := catalog.(canonicalReadCatalog); ok {
		catalog = canonical.paperCatalog
	}
	if sources, ok := catalog.(contentCatalog); ok {
		rows, err := sources.ListPaperSources(ctx, d.Paper.PaperID)
		if err != nil {
			return nil, err
		}
		for _, source := range rows {
			if version := sourceOriginVersion(source.Origin); version > 0 {
				versions[version] = struct{}{}
			}
		}
		if _, registered := versions[requested]; !registered && d.Paper.ArxivID != "" {
			id := fmt.Sprintf("%sv%d", registry.NormalizeArxivID(d.Paper.ArxivID), requested)
			key := paperassets.AssetKey("pdf", id)
			_, bound, err := sources.GetImportedPaperSource(ctx, d.Paper.PaperID, key)
			if err != nil {
				return nil, err
			}
			if bound {
				versions[requested] = struct{}{}
			}
		}
	}
	ordered := slices.Sorted(maps.Keys(versions))
	if ordered == nil {
		ordered = []int{}
	}
	return ordered, nil
}

func isHexSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	var digest [sha256.Size]byte
	_, err := hex.Decode(digest[:], []byte(value))
	return err == nil
}
