package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/objstore"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperassets"
	"github.com/spf13/cobra"
)

type reconcileListing interface {
	ListDirs(context.Context, string) ([]string, error)
	ListPrefix(context.Context, string, int) ([]objstore.ObjectInfo, error)
}

type reconcileBucket struct {
	Kind  string
	Store reconcileListing
}

type reconcileReport struct {
	CheckedAt       time.Time      `json:"checked_at"`
	Method          string         `json:"method"`
	ScannerStatus   string         `json:"scanner_status"`
	Counts          map[string]int `json:"edition_counts"`
	Objects         map[string]int `json:"object_counts"`
	MDWithoutPDF    []string       `json:"markdown_without_pdf"`
	ImagesWithoutMD []string       `json:"images_without_markdown"`
	MDWithoutImages []string       `json:"markdown_without_images"`
	LegacyBarePDF   []string       `json:"legacy_bare_pdf"`
	OtherPrefixes   []string       `json:"other_prefixes"`
}

var reconcileShard = regexp.MustCompile(`^[0-9]{2}(0[1-9]|1[0-2])/$`)

func newStorageReconcileCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:          "reconcile",
		Short:        "Compare legacy PDF, Markdown and image bucket coverage by shard",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig()
			if err != nil {
				return fmt.Errorf("load config: %w", err)
			}
			if !cfg.S3Enabled() {
				return errors.New("storage reconcile requires the configured S3 buckets")
			}
			buckets := make([]reconcileBucket, 0, 3)
			for _, kind := range []string{"pdf", "markdown", "images"} {
				bucket, err := bucketForKind(cfg, kind)
				if err != nil {
					return err
				}
				store, err := objstore.NewS3Store(cfg.S3Endpoint, bucket, cfg.S3AccessKeyID, cfg.S3SecretAccessKey)
				if err != nil {
					return fmt.Errorf("connect %s bucket: %w", kind, err)
				}
				buckets = append(buckets, reconcileBucket{Kind: kind, Store: store})
			}
			report, err := reconcileStorage(cmd.Context(), buckets)
			if err != nil {
				return err
			}
			if err := writeReconcileReport(cmd.OutOrStdout(), report, asJSON); err != nil {
				return err
			}
			if len(report.MDWithoutPDF) > 0 || len(report.ImagesWithoutMD) > 0 {
				return errors.New("legacy storage coverage mismatch")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "write a machine-readable report")
	return cmd
}

func reconcileStorage(ctx context.Context, buckets []reconcileBucket) (reconcileReport, error) {
	report := reconcileReport{
		CheckedAt: time.Now().UTC(), Method: "shard-list",
		ScannerStatus: "not_consulted",
		Objects:       map[string]int{},
		Counts:        map[string]int{}, MDWithoutPDF: []string{}, ImagesWithoutMD: []string{},
		MDWithoutImages: []string{}, LegacyBarePDF: []string{}, OtherPrefixes: []string{},
	}
	sets := make(map[string]map[string]struct{}, len(buckets))
	for _, bucket := range buckets {
		dirs, err := bucket.Store.ListDirs(ctx, "")
		if err != nil {
			return report, fmt.Errorf("%s bucket prefixes: %w", bucket.Kind, err)
		}
		keys := make(map[string]struct{})
		report.Objects[bucket.Kind] = 0
		for _, dir := range dirs {
			if !reconcileShard.MatchString(dir) && dir != "doi/" {
				report.OtherPrefixes = append(report.OtherPrefixes, bucket.Kind+"/"+dir)
				continue
			}
			objects, err := bucket.Store.ListPrefix(ctx, dir, 0)
			if err != nil {
				return report, fmt.Errorf("%s bucket shard %s: %w", bucket.Kind, dir, err)
			}
			report.Objects[bucket.Kind] += len(objects)
			for _, object := range objects {
				id := reconcileObjectID(bucket.Kind, dir, object.Key)
				if id != "" {
					keys[id] = struct{}{}
				}
			}
		}
		sets[bucket.Kind] = keys
		report.Counts[bucket.Kind] = len(keys)
	}
	pdf, md, images := sets["pdf"], sets["markdown"], sets["images"]
	for key := range md {
		if _, ok := pdf[key]; !ok {
			report.MDWithoutPDF = append(report.MDWithoutPDF, key)
		}
		if _, ok := images[key]; !ok {
			report.MDWithoutImages = append(report.MDWithoutImages, key)
		}
	}
	for key := range images {
		if _, ok := md[key]; !ok {
			report.ImagesWithoutMD = append(report.ImagesWithoutMD, key)
		}
	}
	for key := range pdf {
		if legacy, ok := strings.CutPrefix(key, "legacy:"); ok {
			report.LegacyBarePDF = append(report.LegacyBarePDF, legacy)
		}
	}
	for _, list := range [][]string{report.MDWithoutPDF, report.ImagesWithoutMD, report.MDWithoutImages, report.LegacyBarePDF, report.OtherPrefixes} {
		slices.Sort(list)
	}
	return report, nil
}

// Retain category-bearing IDs verbatim. Historical old-style stems
// are tracked separately so a matching number cannot imply identity.
func reconcileObjectID(kind, dir, key string) string {
	rel, ok := strings.CutPrefix(key, dir)
	if !ok || strings.HasSuffix(rel, "/") {
		return ""
	}
	parts := strings.Split(rel, "/")
	if kind == "images" {
		if dir == "doi/" {
			if len(parts) < 3 {
				return ""
			}
			parts = parts[:2]
		} else if _, err := paperassets.Parse(parts[0]); err == nil && len(parts) >= 2 {
			parts = parts[:1]
		} else if len(parts) >= 3 {
			parts = parts[:2]
		} else {
			return ""
		}
	} else {
		ext := path.Ext(parts[len(parts)-1])
		if kind == "pdf" && ext != ".pdf" || kind == "markdown" && ext != ".md" {
			return ""
		}
		parts[len(parts)-1] = strings.TrimSuffix(parts[len(parts)-1], ext)
	}
	if dir == "doi/" && len(parts) == 2 {
		identifier, ok := paperassets.ValidateDOI(parts[0] + "/" + paperassets.DOIDecodeStem(parts[1]))
		if ok {
			return "doi:" + identifier
		}
		return ""
	}
	parsed, err := paperassets.Parse(strings.Join(parts, "/"))
	if err != nil || parsed.Version == "" || parsed.YYMM+"/" != dir {
		return ""
	}
	if parsed.IsBare {
		return "legacy:" + parsed.Stem
	}
	return "arxiv:" + parsed.Canonical
}

func writeReconcileReport(out io.Writer, report reconcileReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	var output strings.Builder
	fmt.Fprintf(&output, "%s legacy bucket editions: PDF=%d Markdown=%d images=%d (scanner not consulted)\n",
		report.CheckedAt.Format(time.RFC3339), report.Counts["pdf"], report.Counts["markdown"], report.Counts["images"])
	for _, section := range []struct {
		Label string
		IDs   []string
	}{
		{"Markdown without PDF", report.MDWithoutPDF},
		{"Images without Markdown", report.ImagesWithoutMD},
		{"Markdown without images", report.MDWithoutImages},
		{"Bare legacy PDF needing category verification", report.LegacyBarePDF},
		{"Other top-level prefixes", report.OtherPrefixes},
	} {
		fmt.Fprintf(&output, "%s (%d)\n", section.Label, len(section.IDs))
		for _, id := range section.IDs {
			fmt.Fprintln(&output, "  "+id)
		}
	}
	_, err := io.WriteString(out, output.String())
	return err
}
