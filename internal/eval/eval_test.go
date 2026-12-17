package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
		t.Logf("MISMATCH %s (%s) title=%q expected=%q predicted=%q outcome=%s conf=%.3f neg=%q uncert=%q",
			m.CaseID, m.Kind, m.Title, m.Expected, m.Predicted, m.Outcome, m.Confidence, m.NegativeReason, m.SpoilerUncert)
	}

	if rep.TotalCases < 165 {
		t.Fatalf("expected >= 165 labelled cases, got %d", rep.TotalCases)
	}
	if rep.HighConfPredicted == 0 || rep.HighConfPrecision < 0.98 {
		t.Fatalf("high-confidence media precision %.2f%% (%d/%d) below 98%% target",
			rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted)
	}
	if rep.ExplicitEpPredicted == 0 || rep.ExplicitEpPrecision < 0.95 {
		t.Fatalf("explicit episode precision %.2f%% (%d/%d) below 95%% target",
			rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	}
	if rep.NegativeFalsePositives > 0 {
		t.Fatalf("expected 0 false positives on labelled negatives, got %d (FPR=%.2f%%)",
			rep.NegativeFalsePositives, rep.FalsePositiveRate*100)
	}
	if rep.MultiCases < 2 || rep.MultiCorrect != rep.MultiCases {
		t.Fatalf("expected all %d multi-show comparisons to succeed, got %d/%d",
			rep.MultiCases, rep.MultiCorrect, rep.MultiCases)
	}
	if rep.FalsePositiveRate > 0 {
		t.Fatalf("expected labelled FalsePositiveRate == 0, got %.4f", rep.FalsePositiveRate)
	}
	if rep.SubcategoryTotal > 0 && rep.SubcategoryAccuracy < 0.90 {
		t.Fatalf("expected labelled SubcategoryAccuracy >= 90%%, got %.2f%% (%d/%d)",
			rep.SubcategoryAccuracy*100, rep.SubcategoryCorrect, rep.SubcategoryTotal)
	}
	if rep.OutcomeSingleCount+rep.OutcomeMultiCount+rep.OutcomeAmbiguousCount+rep.OutcomeNoneCount != rep.TotalCases {
		t.Fatalf("outcome counts do not sum to TotalCases=%d", rep.TotalCases)
	}
}

func TestHeldOutDatasetEvaluationAndDisjointness(t *testing.T) {
	shows := filepath.Join("..", "..", "shows.example.yaml")
	meta := filepath.Join("..", "..", "testdata", "pilot", "catalogue_metadata.json")
	labelledPath := filepath.Join("..", "..", "testdata", "eval", "labelled_dataset.json")
	heldOutPath := filepath.Join("..", "..", "testdata", "eval", "held_out_dataset.json")

	// 1. Verify strict disjointness (IDs, URLs, and case-folded titles) between datasets.
	var labDS, hoDS Dataset
	labRaw, err := os.ReadFile(labelledPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(labRaw, &labDS); err != nil {
		t.Fatal(err)
	}
	hoRaw, err := os.ReadFile(heldOutPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(hoRaw, &hoDS); err != nil {
		t.Fatal(err)
	}
	if len(hoDS.Cases) < 50 {
		t.Fatalf("expected >= 50 held-out cases, got %d", len(hoDS.Cases))
	}

	seenIDs := make(map[string]bool, len(labDS.Cases))
	seenURLs := make(map[string]bool, len(labDS.Cases))
	seenTitles := make(map[string]bool, len(labDS.Cases))
	for _, c := range labDS.Cases {
		seenIDs[c.ID] = true
		seenURLs[c.URL] = true
		seenTitles[strings.ToLower(strings.TrimSpace(c.Title))] = true
	}
	for _, c := range hoDS.Cases {
		if seenIDs[c.ID] || seenURLs[c.URL] || seenTitles[strings.ToLower(strings.TrimSpace(c.Title))] {
			t.Fatalf("held-out case %s (%q) overlaps with labelled_dataset.json", c.ID, c.Title)
		}
		for _, lc := range labDS.Cases {
			if tokenJaccard(c.Title, lc.Title) >= 0.85 {
				t.Fatalf("held-out case %s (%q) too similar (Jaccard >= 0.85) to labelled case %s (%q)",
					c.ID, c.Title, lc.ID, lc.Title)
			}
		}
	}

	// 2. Run held-out evaluation and assert safety targets.
	rep, err := RunDataset(context.Background(), shows, meta, heldOutPath, 0.95, 0.75)
	if err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	_ = FormatTerminal(&buf, rep)
	t.Log("\n" + buf.String())
	for _, m := range rep.Mismatches {
		t.Logf("HELD-OUT MISMATCH %s (%s) title=%q expected=%q predicted=%q outcome=%s conf=%.3f neg=%q uncert=%q",
			m.CaseID, m.Kind, m.Title, m.Expected, m.Predicted, m.Outcome, m.Confidence, m.NegativeReason, m.SpoilerUncert)
	}

	if rep.HighConfPredicted == 0 || rep.HighConfPrecision < 0.98 {
		t.Fatalf("held-out high-confidence precision %.2f%% (%d/%d) below 98%% target",
			rep.HighConfPrecision*100, rep.HighConfMediaCorrect, rep.HighConfPredicted)
	}
	if rep.ExplicitEpPredicted == 0 || rep.ExplicitEpPrecision < 0.95 {
		t.Fatalf("held-out explicit episode precision %.2f%% (%d/%d) below 95%% target",
			rep.ExplicitEpPrecision*100, rep.ExplicitEpCorrect, rep.ExplicitEpPredicted)
	}
	if rep.MediaRecall < 0.98 {
		t.Fatalf("held-out media recall %.2f%% (%d/%d) below 98%%",
			rep.MediaRecall*100, rep.MediaTruePositives, rep.PositiveCases)
	}
	if rep.FalsePositiveRate > 0 {
		t.Fatalf("held-out FalsePositiveRate %.4f > 0", rep.FalsePositiveRate)
	}
	if rep.MultiCases > 0 && rep.MultiCorrect != rep.MultiCases {
		t.Fatalf("held-out MultiCorrect %d/%d < 100%%", rep.MultiCorrect, rep.MultiCases)
	}
	if rep.SubcategoryTotal > 0 && rep.SubcategoryAccuracy < 0.85 {
		t.Fatalf("held-out SubcategoryAccuracy %.2f%% (%d/%d) below 85%%",
			rep.SubcategoryAccuracy*100, rep.SubcategoryCorrect, rep.SubcategoryTotal)
	}

	// 3. Verify none of the external-show cases (ho-001..ho-020) force-matched into the 10-show catalogue.
	for _, m := range rep.Mismatches {
		if m.Kind == "false_positive" && m.CaseID >= "ho-001" && m.CaseID <= "ho-020" {
			t.Fatalf("external show %s (%q) force-matched into 10-show catalogue: %s",
				m.CaseID, m.Title, m.Predicted)
		}
	}

	// 4. Verify WriteMarkdown emits extended v2 fields cleanly.
	mdPath := filepath.Join(t.TempDir(), "eval-summary.md")
	if err := WriteMarkdown(mdPath, rep); err != nil {
		t.Fatal(err)
	}
	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"False-positive rate (FPR)", "Ambiguous outcome rate", "Multi-show comparison accuracy"} {
		if !strings.Contains(string(mdBytes), want) {
			t.Fatalf("expected %q in generated Markdown report", want)
		}
	}
}

func tokenJaccard(a, b string) float64 {
	toks := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, tok := range strings.Fields(strings.ToLower(s)) {
			clean := strings.Trim(tok, ".,:;!?\"'()[]-_/|")
			if clean != "" {
				m[clean] = true
			}
		}
		return m
	}
	sa, sb := toks(a), toks(b)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	union := len(sb)
	for k := range sa {
		if sb[k] {
			inter++
		} else {
			union++
		}
	}
	return float64(inter) / float64(union)
}

func TestBlindDatasetEvaluationAndDisjointness(t *testing.T) {
	shows := filepath.Join("..", "..", "shows.example.yaml")
	meta := filepath.Join("..", "..", "testdata", "pilot", "catalogue_metadata.json")
	labelledPath := filepath.Join("..", "..", "testdata", "eval", "labelled_dataset.json")
	heldOutPath := filepath.Join("..", "..", "testdata", "eval", "held_out_dataset.json")
	blindPath := filepath.Join("..", "..", "testdata", "eval", "blind_eval_dataset.json")

	loadDS := func(p string) Dataset {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var ds Dataset
		if err := json.Unmarshal(b, &ds); err != nil {
			t.Fatal(err)
		}
		return ds
	}

	labDS := loadDS(labelledPath)
	hoDS := loadDS(heldOutPath)
	blindDS := loadDS(blindPath)
	if len(blindDS.Cases) < 30 {
		t.Fatalf("expected >= 30 blind eval cases, got %d", len(blindDS.Cases))
	}

	seenIDs := map[string]bool{}
	seenURLs := map[string]bool{}
	seenTitles := map[string]bool{}
	var prior []EvalCase
	for _, ds := range []Dataset{labDS, hoDS} {
		for _, c := range ds.Cases {
			seenIDs[c.ID] = true
			seenURLs[c.URL] = true
			seenTitles[strings.ToLower(strings.TrimSpace(c.Title))] = true
			prior = append(prior, c)
		}
	}

	for _, c := range blindDS.Cases {
		if seenIDs[c.ID] || seenURLs[c.URL] || seenTitles[strings.ToLower(strings.TrimSpace(c.Title))] {
			t.Fatalf("blind case %s (%q) overlaps labelled/held-out datasets", c.ID, c.Title)
		}
		for _, pc := range prior {
			if tokenJaccard(c.Title, pc.Title) >= 0.75 {
				t.Fatalf("blind case %s (%q) too similar (Jaccard >= 0.75) to %s (%q)",
					c.ID, c.Title, pc.ID, pc.Title)
			}
		}
	}

	rep, err := RunDataset(context.Background(), shows, meta, blindPath, 0.95, 0.75)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	_ = FormatTerminal(&buf, rep)
	t.Log("\n" + buf.String())
	for _, m := range rep.Mismatches {
		t.Logf("BLIND MISMATCH %s (%s) title=%q expected=%q predicted=%q outcome=%s conf=%.3f neg=%q uncert=%q",
			m.CaseID, m.Kind, m.Title, m.Expected, m.Predicted, m.Outcome, m.Confidence, m.NegativeReason, m.SpoilerUncert)
	}

	if rep.TotalCases < 30 {
		t.Fatalf("expected >= 30 blind cases, got %d", rep.TotalCases)
	}
	if rep.OutcomeSingleCount+rep.OutcomeMultiCount+rep.OutcomeAmbiguousCount+rep.OutcomeNoneCount != rep.TotalCases {
		t.Fatalf("blind outcome counts do not sum to TotalCases=%d", rep.TotalCases)
	}
}
