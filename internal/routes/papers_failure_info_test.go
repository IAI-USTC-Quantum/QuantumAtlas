package routes

import (
	"errors"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/arxiv"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/downloader"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/mineru"
	"strings"
	"testing"
)

func TestPaperFailureInfo(t *testing.T) {
	for _, tc := range []struct {
		err          error
		code, source string
	}{
		{arxiv.ErrForbidden, "pdf_forbidden", "doi"},
		{downloader.ErrPDFIdentityUnproven, "pdf_identity_unproven", "doi"},
		{mineru.ErrNoDOISource, "pdf_not_found", "doi"},
		{&mineru.Error{Code: "A0211"}, "mineru_auth_failed", "mineru"},
		{&mineru.Error{Code: "parsing_failed"}, "parsing_failed", "mineru"},
	} {
		j := &mineru.Job{State: mineru.JobStateFailed, Phase: mineru.PhaseErrorFetching, Canonical: "10.1175/jcli-d-20-0166.1", ErrKind: mineru.ErrFatal, Err: errors.Join(tc.err, errors.New("private info"))}
		if tc.source == "mineru" {
			j.Phase = mineru.PhaseErrorConverting
		}
		var e paperStatusEntry
		e.applyJob(j)
		b := map[string]any{}
		addJobFailure(b, j)
		if e.Code != tc.code || e.SourceType != tc.source || e.Kind != "fatal" || e.State != "failed" || e.Error == "" || strings.Contains(e.Error, "private") || b["detail"] != e.Error || b["code"] != e.Code || b["retryable"] != false {
			t.Fatalf("unexpected error %+v %v", e, b)
		}
	}
}
