package eval

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

func TestLabelledDatasetEvaluation(t *testing.T) {
	shows := filepath.Join("..", "..", "shows.example.yaml")
	meta := filepath.Join("..", "..", "testdata", "pilot", "catalogue_metadata.json")
	ds := filepath.Join("..", "..", "testdata", "eval", "labelled_dataset.json")

	rep, err := RunDataset(context.Background(), shows, meta, ds, 0.95, 0.75)
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	_ = FormatTerminal(&buf, rep)
	t.Log("\n" + buf.String())
	for _, m := range rep.Mismatches {
		t.Logf("MISMATCH %s (%s) title=%q expected=%q predicted=%q conf=%.3f neg=%q",
			m.CaseID, m.Kind, m.Title, m.Expected, m.Predicted, m.Confidence, m.NegativeReason)
	}

	if rep.TotalCases != 125 {
		t.Fatalf("expected 125 labelled cases, got %d", rep.TotalCases)
	}
	if rep.HighConfPredicted == 0 || rep.HighConfPrecision < 0.98 {
		t.Fatalf("high-confidence media precision %.2f%% (%d/%d) below 98%% target",
			rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted)
	}
	if rep.ExplicitEpPredicted == 0 || rep.ExplicitEpPrecision < 0.95 {
		t.Fatalf("explicit episode precision %.2f%% (%d/%d) below 95%% target",
			rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	}
	if rep.MediaFalsePositives > 1 {
		t.Fatalf("unexpected media false positives: %d", rep.MediaFalsePositives)
	}
}
