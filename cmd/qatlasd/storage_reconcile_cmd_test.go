package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/objstore"
)

type reconcileTestListing struct {
	keys []string
	err  error
}

func (store reconcileTestListing) ListDirs(context.Context, string) ([]string, error) {
	return []string{"0207/", "2501/", "doi/"}, nil
}

func (store reconcileTestListing) ListPrefix(_ context.Context, prefix string, _ int) ([]objstore.ObjectInfo, error) {
	if prefix == "" {
		return nil, errors.New("whole-bucket recursive listing")
	}
	var infos []objstore.ObjectInfo
	for _, key := range store.keys {
		if strings.HasPrefix(key, prefix) {
			infos = append(infos, objstore.ObjectInfo{Key: key})
		}
	}
	return infos, store.err
}

func TestStorageReconcileReportsEditionCoverage(t *testing.T) {
	buckets := []reconcileBucket{
		{"pdf", reconcileTestListing{keys: []string{
			"0207/0207065v1.pdf", "2501/2501.00001v1.pdf", "doi/10.1234/foo__bar.pdf",
		}}},
		{"markdown", reconcileTestListing{keys: []string{
			"0207/quant-ph/0207065v1.md", "2501/2501.00001v1.md", "doi/10.1234/foo__bar.md",
			"2501/2501.00001v1.json",
		}}},
		{"images", reconcileTestListing{keys: []string{
			"0207/hep-th/0207065v1/figure.png", "doi/10.1234/foo__bar/figure.png",
		}}},
	}
	report, err := reconcileStorage(t.Context(), buckets)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(report.MDWithoutPDF, []string{"arxiv:quant-ph/0207065v1"}) ||
		!slices.Equal(report.ImagesWithoutMD, []string{"arxiv:hep-th/0207065v1"}) ||
		!slices.Equal(report.MDWithoutImages, []string{"arxiv:2501.00001v1", "arxiv:quant-ph/0207065v1"}) ||
		!slices.Equal(report.LegacyBarePDF, []string{"0207065v1"}) {
		t.Fatalf("unexpected coverage: %+v", report)
	}
	if report.Counts["markdown"] != 3 || report.Objects["markdown"] != 4 {
		t.Fatalf("object and edition counts were conflated: %+v", report)
	}
}

func TestStorageReconcileRejectsFailedShardListing(t *testing.T) {
	unavailable := errors.New("partial shard unavailable")
	_, err := reconcileStorage(t.Context(), []reconcileBucket{{"pdf", reconcileTestListing{err: unavailable}}})
	if !errors.Is(err, unavailable) {
		t.Fatalf("listing failure reported as successful audit: %v", err)
	}
}
