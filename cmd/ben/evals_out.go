package main

import (
	"fmt"
	"os"
	"path/filepath"

	"hop.top/ben/internal/run"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
)

// Artifact file names written by `ben run --evals-dir`.
const (
	evalsMarkdownName = "EVALUATIONS.md"
	evalsLockName     = "evals.lock.json"
)

// writeEvalArtifacts renders the skill-eval report for run r into dir:
// EVALUATIONS.md and its sibling evals.lock.json.
func writeEvalArtifacts(dir string, s *spec.Spec, r *run.Run) error {
	rep, err := skilleval.NewReport(s, r)
	if err != nil {
		return fmt.Errorf("evals report: %w", err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("evals report: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, evalsMarkdownName), rep.Markdown(), 0o644); err != nil {
		return fmt.Errorf("evals report: %w", err)
	}
	lock, err := rep.Lock()
	if err != nil {
		return fmt.Errorf("evals lock: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, evalsLockName), lock, 0o644); err != nil {
		return fmt.Errorf("evals lock: %w", err)
	}
	return nil
}
