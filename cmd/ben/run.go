package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"hop.top/ben/internal/adapter"
	"hop.top/ben/internal/bench"
	"hop.top/ben/internal/metrics"
	"hop.top/ben/internal/plugin"
	"hop.top/ben/internal/reporter"
	"hop.top/ben/internal/run"
	"hop.top/ben/internal/scorer"
	"hop.top/ben/internal/skilleval"
	"hop.top/ben/internal/spec"
	"hop.top/ben/internal/storage"
	"hop.top/ben/internal/version"
	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/kit/go/console/progress"
	"hop.top/kit/go/core/xdg"
)

func runCmd(v *viper.Viper) *cobra.Command {
	var (
		suitePath   string
		taskDesc    string
		candidates  []string
		selected    []string
		metricList  []string
		scorerStr   string
		inputKV     map[string]string
		repeat      int
		warmup      int
		aggregate   string
		order       string
		recordHost  bool
		failOn      []string
		baseline    string
		directionKV map[string]string
		evalsDir    string
	)

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run a benchmark suite or inline task",
		Long: `Run a benchmark suite or inline task and persist the result.

Safe retry: this command is not idempotent. Each
invocation produces a new run with a fresh run-id; runs are not
deduplicated locally. Callers that need at-most-once semantics across
restarts should persist run-ids client-side or use suite-level metadata
to identify duplicates.`,
		Annotations: map[string]string{
			"kit/side-effect":    "write",
			"kit/idempotent":     "no",
			"kit/top-level-verb": "true",
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			rf := repeatFlags{aggregate: aggregate}
			if cmd.Flags().Changed("repeat") {
				rf.repeat = &repeat
			}
			if cmd.Flags().Changed("warmup") {
				rf.warmup = &warmup
			}
			if err := validateOrder(order); err != nil {
				return err
			}
			sel := candidateSelection{names: selected, set: cmd.Flags().Changed("candidate")}
			if err := sel.validateFlags(suitePath, taskDesc, candidates); err != nil {
				return err
			}
			fo, err := newFailOnPlan(failOn, baseline, directionKV)
			if err != nil {
				return err
			}
			if cli.IsDryRun(cmd) {
				return runDryRun(cmd, v, suitePath, taskDesc, candidates, metricList, scorerStr, sel, rf, fo)
			}
			return runBenchmark(cmd.Context(), v, suitePath, taskDesc, candidates, metricList, scorerStr, inputKV, rf, recordHost, sel, order, fo, evalsDir)
		},
	}

	f := cmd.Flags()
	f.StringVar(&suitePath, "suite", "", "Path to suite YAML spec file (mutually exclusive with --task)")
	f.StringVar(&taskDesc, "task", "", "Inline task description (mutually exclusive with --suite)")
	f.StringSliceVar(&candidates, "candidates", nil, "Candidates: name=adapter=cmd,... (adapter defaults to cli)")
	f.StringSliceVar(&selected, "candidate", nil, "Run only the named suite candidate(s), in suite order; repeatable or comma-separated (requires --suite)")
	f.StringSliceVar(&metricList, "metric", nil, "Metrics to collect (e.g. latency_ms,exit_code,cpu_ms,max_rss_kb)")
	f.StringVar(&scorerStr, "scorer", "raw", "Scoring strategy: single:<metric>, weighted:<m>=<w>,..., raw")
	f.IntVar(&repeat, "repeat", 1, "Execute each candidate N times; metrics report the aggregate (mean by default), metric_stats the spread")
	f.IntVar(&warmup, "warmup", 0, "Discarded warmup runs per candidate (overrides suite warmup)")
	f.StringVar(&aggregate, "aggregate", "", "Value kept per metric across repeats: mean (default), median, p95")
	f.StringVar(&order, "order", orderRank, "Result order in the report and JSON results: rank (default, best first) or suite (suite-file candidate order; --candidates flag order inline)")
	f.StringVar(&evalsDir, "evals-dir", "", "Directory to write EVALUATIONS.md and evals.lock.json into (kind: skill-eval suites only; created if missing)")
	f.BoolVar(&recordHost, "record-host", false, "Record the machine hostname in result metadata (default: omitted)")
	f.StringArrayVar(&failOn, "fail-on", nil, "Regression gate, repeatable: metric<op>value (op < <= > >= == !=, fails when true) or metric:slack (worse than --baseline by more than slack); exit 4 BEN_REGRESSION")
	f.StringVar(&baseline, "baseline", "", "Baseline run id for metric:slack --fail-on expressions")
	f.StringToStringVar(&directionKV, "direction", nil, "Per-metric improvement direction for metric:slack: metric=min|max (default: min for latency_ms/cost_usd, max otherwise)")
	f.StringToStringVar(&inputKV, "input", nil, "Input key=value pairs passed to candidates")

	return cmd
}

// Result orderings for --order.
const (
	orderRank  = "rank"
	orderSuite = "suite"
)

// validateOrder rejects unknown --order values.
func validateOrder(order string) error {
	switch order {
	case orderRank, orderSuite:
		return nil
	}
	return output.UsageError(fmt.Sprintf("--order must be %s or %s, got %q", orderRank, orderSuite, order))
}

// inSuiteOrder reorders results (ranked, best first) to follow names.
// Rank, score and the winner are untouched.
func inSuiteOrder(results []run.CandidateResult, names []string) []run.CandidateResult {
	out := make([]run.CandidateResult, 0, len(results))
	used := make([]bool, len(results))
	for _, n := range names {
		for i, r := range results {
			if !used[i] && r.Name == n {
				used[i] = true
				out = append(out, r)
				break
			}
		}
	}
	return out
}

// candidateSelection is the parsed --candidate flag. set distinguishes
// "flag absent" from "flag given with no usable value".
type candidateSelection struct {
	names []string
	set   bool
}

// validateFlags rejects --candidate combined with inline-mode flags, or
// given without --suite, and empty values.
func (c candidateSelection) validateFlags(suitePath, taskDesc string, inline []string) error {
	if !c.set {
		return nil
	}
	if taskDesc != "" || len(inline) > 0 {
		return output.UsageError("--candidate selects from a suite; it cannot be combined with --task or --candidates")
	}
	if suitePath == "" {
		return output.UsageError("--candidate requires --suite")
	}
	if len(c.names) == 0 {
		return output.UsageError("--candidate requires a non-empty candidate name")
	}
	for _, n := range c.names {
		if strings.TrimSpace(n) == "" {
			return output.UsageError("--candidate requires a non-empty candidate name")
		}
	}
	return nil
}

// apply narrows s.Candidates to the selected names, preserving suite
// order and dropping duplicate names. Unknown names are a usage error
// listing the valid ones. It is a no-op when the flag was not given.
func (c candidateSelection) apply(s *spec.Spec) error {
	if !c.set {
		return nil
	}
	want := make(map[string]bool, len(c.names))
	for _, n := range c.names {
		want[strings.TrimSpace(n)] = true
	}
	valid := make([]string, 0, len(s.Candidates))
	known := make(map[string]bool, len(s.Candidates))
	for _, cand := range s.Candidates {
		valid = append(valid, cand.Name)
		known[cand.Name] = true
	}
	var unknown []string
	for n := range want {
		if !known[n] {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return output.UsageError(fmt.Sprintf("unknown candidate(s) %s; valid candidates: %s",
			strings.Join(unknown, ", "), strings.Join(valid, ", ")))
	}
	kept := make([]spec.Candidate, 0, len(want))
	for _, cand := range s.Candidates {
		if want[cand.Name] {
			kept = append(kept, cand)
			// Duplicate suite names would otherwise match twice.
			delete(want, cand.Name)
		}
	}
	s.Candidates = kept
	return nil
}

// selectedNames returns the names of the kept candidates when the flag
// was given, else nil (full run).
func (c candidateSelection) selectedNames(s *spec.Spec) []string {
	if !c.set {
		return nil
	}
	out := make([]string, len(s.Candidates))
	for i, cand := range s.Candidates {
		out[i] = cand.Name
	}
	return out
}

// repeatFlags holds CLI overrides for suite repetition settings; nil/empty
// means the flag was not given.
type repeatFlags struct {
	repeat, warmup *int
	aggregate      string
}

// apply overrides s with any flags that were set and validates the result.
func (r repeatFlags) apply(s *spec.Spec) error {
	if r.repeat != nil {
		s.Repeat = *r.repeat
	}
	if r.warmup != nil {
		s.Warmup = *r.warmup
	}
	if r.aggregate != "" {
		s.Aggregate = r.aggregate
	}
	if s.Repeat < 0 || s.Warmup < 0 {
		return fmt.Errorf("--repeat and --warmup must be >= 0")
	}
	switch s.Aggregate {
	case "", "median", "mean", "p95":
		return nil
	}
	return fmt.Errorf("--aggregate must be median, mean or p95, got %q", s.Aggregate)
}

// runBenchmark is the main logic; separated for testability.
func runBenchmark(
	ctx context.Context,
	v *viper.Viper,
	suitePath, taskDesc string,
	candidates, metricList []string,
	scorerStr string,
	inputKV map[string]string,
	rf repeatFlags,
	recordHost bool,
	sel candidateSelection,
	order string,
	fo *failOnPlan,
	evalsDir string,
) error {
	if rf.repeat != nil && *rf.repeat < 1 {
		return output.UsageError("--repeat must be >= 1")
	}
	// Resolve the baseline up front: a typo'd id must not cost a full run.
	baselineRun, err := fo.loadBaseline(ctx)
	if err != nil {
		return err
	}
	// progress is selected by kit/cli from --progress-format /
	// --format (§6.5). Human reporter for TTY, JSONL when
	// --format json (or explicit --progress-format json), Discard
	// when --quiet.
	prog := progress.FromContext(ctx)

	// 0. Discover binary plugins on PATH.
	registry := plugin.DiscoverAll()

	// 1. Load spec.
	prog.Emit(ctx, progress.Event{Phase: "load_spec", Item: suitePath})
	var s *spec.Spec
	if suitePath != "" && taskDesc != "" {
		return fmt.Errorf("--suite and --task are mutually exclusive")
	}
	if suitePath != "" {
		loaded, err := spec.Load(suitePath)
		if err != nil {
			return fmt.Errorf("load suite: %w", err)
		}
		s = loaded
	} else {
		// Normalize candidate format: support "name=adapter=cmd" with "=" as separator.
		normalized := make([]string, len(candidates))
		for i, c := range candidates {
			// Convert "name=adapter=cmd" → "name,adapter,cmd" for spec.FromFlags.
			parts := strings.SplitN(c, "=", 3)
			normalized[i] = strings.Join(parts, ",")
		}
		ff := &spec.FromFlags{
			Task:       taskDesc,
			Candidates: normalized,
			Metrics:    metricList,
			Scorer:     scorerStr,
			Input:      inputKV,
		}
		loaded, err := ff.ToSpec()
		if err != nil {
			return fmt.Errorf("build spec: %w", err)
		}
		s = loaded
	}

	if evalsDir != "" && s.EffectiveKind() != spec.KindSkillEval {
		return output.UsageError("--evals-dir applies to kind: skill-eval suites only")
	}
	if err := sel.apply(s); err != nil {
		return err
	}
	if err := rf.apply(s); err != nil {
		return err
	}

	// 1b. Load config-declared metric plugins (e.g. llm_judge).
	var pluginCfgs []plugin.MetricPluginConfig
	if err := v.UnmarshalKey("plugins.metrics", &pluginCfgs); err == nil && len(pluginCfgs) > 0 {
		if err := plugin.LoadMetricPlugins(pluginCfgs); err != nil {
			return fmt.Errorf("load metric plugins: %w", err)
		}
	}

	// 2. Determine metrics to collect.
	metricsToCollect := s.Metrics
	if len(metricsToCollect) == 0 {
		// Default: collect all builtins.
		all := metrics.All()
		for name := range all {
			metricsToCollect = append(metricsToCollect, name)
		}
	}

	if err := fo.checkMetrics(metricsToCollect); err != nil {
		return err
	}

	// 3. Build scorer.
	sc, err := scorer.Parse(s.Scorer.Strategy, s.Scorer.Weights)
	if err != nil {
		return fmt.Errorf("parse scorer: %w", err)
	}

	// 4. Run each candidate.
	cliAdapter := adapter.NewCLI()
	scorerInputs := make([]scorer.CandidateResult, 0, len(s.Candidates))
	trialsByName := make(map[string][]map[string]float64, len(s.Candidates))
	// Candidates the adapter stopped early: not scored, only reported.
	stopByName := map[string]*bench.StopInfo{}
	skippedByName := map[string][]string{}
	for i, c := range s.Candidates {
		prog.Emit(ctx, progress.Event{
			Phase: "run_candidate",
			Item:  c.Name,
			Bytes: int64(i + 1),
			Total: int64(len(s.Candidates)),
		})
		adpt, ok := resolveAdapter(c.Adapter, cliAdapter, registry)
		if !ok {
			return fmt.Errorf("unknown adapter %q for candidate %q", c.Adapter, c.Name)
		}
		if s.EffectiveKind() == spec.KindSkillEval {
			// One cell = every eval case through the model adapter, each
			// response scored by eva's prose-assertion evaluator.
			adpt = &skilleval.Runner{Spec: s, Model: adpt, Eval: adapter.NewEva(), Warmup: s.Warmup, Repeat: s.Repeat}
		}

		oc := bench.Measure(ctx, adpt, c, s.Task.Inputs(), metricsToCollect, bench.Options{
			Repeat: s.Repeat, Warmup: s.Warmup, Aggregate: s.Aggregate,
		})
		cr := scorer.CandidateResult{
			Name:      c.Name,
			Metrics:   oc.Metrics,
			RawOutput: oc.Output,
			Err:       oc.Err,
		}
		trialsByName[c.Name] = oc.Trials
		if oc.Stop != nil {
			stopByName[c.Name] = oc.Stop
			warnStoppedEarly(v, c.Name, oc.Stop)
		}
		if len(oc.Skipped) > 0 {
			skippedByName[c.Name] = oc.Skipped
			warnSkipped(v, c.Name, oc.Skipped)
		}
		scorerInputs = append(scorerInputs, cr)
	}

	for _, mname := range metricsToCollect {
		if _, ok := metrics.Get(mname); ok {
			continue
		}
		// A skill-eval cell with nothing scored has no accuracy; that is a
		// missing metric (ranks last), not a failed run.
		if mname == "accuracy" && s.EffectiveKind() == spec.KindSkillEval {
			continue
		}
		for _, cr := range scorerInputs {
			// A stopped-early candidate has no such metric by design.
			if stopByName[cr.Name] != nil {
				continue
			}
			if _, exists := cr.Metrics[mname]; !exists {
				return fmt.Errorf("metric %q unavailable for candidate %q", mname, cr.Name)
			}
		}
	}

	// 4c. Validate the scored metric actually exists somewhere (BUG-3):
	// a bogus "single:<metric>" must be an error, not a silent all-zero
	// ranking.
	if m, ok := scorer.SingleMetric(s.Scorer.Strategy); ok {
		found := false
		for _, cr := range scorerInputs {
			if _, exists := cr.Metrics[m]; exists {
				found = true
				break
			}
		}
		if !found && len(stopByName) == 0 && !(m == "accuracy" && s.EffectiveKind() == spec.KindSkillEval) {
			return fmt.Errorf("scorer: metric %q not in run (collected: %s)", m, strings.Join(metricsToCollect, ", "))
		}
	}

	// 5. Score.
	prog.Emit(ctx, progress.Event{Phase: "score", Item: s.Scorer.Strategy})
	scored := sc.Score(scorerInputs)

	// 6. Build run.Run.
	var hostname string
	if recordHost {
		hostname, _ = os.Hostname()
	}
	runID := ulid.Make().String()
	candidates2 := make([]run.CandidateResult, len(scored))
	for i, sr := range scored {
		cr := run.CandidateResult{
			Name:        sr.Name,
			Metrics:     sr.Metrics,
			RawOutput:   sr.RawOutput,
			Trials:      trialsByName[sr.Name],
			MetricStats: run.ComputeStats(trialsByName[sr.Name]),

			MissingMetrics: sr.MissingMetrics,
		}
		if s.Scorer.Strategy != "raw" {
			rank := sr.Rank
			cr.Rank = &rank
			// Missing metric => no score (null), not a 0 placeholder.
			if len(sr.MissingMetrics) == 0 {
				score := sr.Score
				cr.Score = &score
			}
		}
		if sr.Err != nil {
			cr.Error = sr.Err.Error()
		}
		if st := stopByName[sr.Name]; st != nil {
			cr.StoppedEarly = true
			cr.StopReason = st.Reason
			cr.NotRun = st.NotRun
		}
		cr.SkippedCategories = skippedByName[sr.Name]
		candidates2[i] = cr
	}

	if order == orderSuite {
		suiteNames := make([]string, len(s.Candidates))
		for i, c := range s.Candidates {
			suiteNames[i] = c.Name
		}
		candidates2 = inSuiteOrder(candidates2, suiteNames)
	}

	var winner *string
	if s.Scorer.Strategy != "raw" && len(scored) > 0 {
		for _, sr := range scored {
			if sr.Rank == 1 {
				w := sr.Name
				winner = &w
				break
			}
		}
	}

	r := &run.Run{
		RunID:        runID,
		Suite:        s.Name,
		SuiteVersion: s.Version,
		Timestamp:    time.Now().UTC(),
		Scorer: run.ScorerConfig{
			Strategy: s.Scorer.Strategy,
			Weights:  s.Scorer.Weights,
		},
		Warmup:     s.Warmup,
		Repeat:     max(s.Repeat, 1),
		Aggregate:  s.Aggregate,
		Candidates: candidates2,
		Winner:     winner,
		Metadata: run.Metadata{
			Host:       hostname,
			BenVersion: version.String(),

			CandidatesFilter: sel.selectedNames(s),
		},
	}

	// 7. Persist.
	prog.Emit(ctx, progress.Event{Phase: "persist", Item: r.RunID})
	dataDir, err := resolveDataDir()
	if err != nil {
		return fmt.Errorf("resolve data dir: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	store, err := storage.Open(dataDir)
	if err != nil {
		return fmt.Errorf("open storage: %w", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Save(ctx, r); err != nil {
		// Non-fatal: report continues even if persistence failed.
		slog.Warn("save run", "run_id", r.RunID, "err", err)
	}
	if err := store.IndexRun(ctx, r); err != nil {
		slog.Warn("index run", "run_id", r.RunID, "err", err)
	}

	// 8. Report.
	prog.Emit(ctx, progress.Event{Phase: "report", Item: r.RunID})
	if evalsDir != "" {
		if err := writeEvalArtifacts(evalsDir, s, r); err != nil {
			return err
		}
	}
	format := v.GetString("format")

	// Check registry for binary reporter plugins before falling back to built-ins.
	if format != "" && format != "json" && format != "yaml" && format != "table" {
		if pluginRep, ok := registry.LookupReporter(format); ok {
			return pluginRep.Report(os.Stdout, r)
		}
	}

	rep, err := reporter.NewWithOptions(format, reporter.Options{KeepOrder: order == orderSuite})
	if err != nil {
		return fmt.Errorf("reporter: %w", err)
	}
	if err := rep.Report(os.Stdout, r); err != nil {
		return err
	}

	// 9. Gate. The run is already persisted and reported, so a failing CI
	// run keeps its record.
	if fo == nil {
		return nil
	}
	res, err := fo.evaluate(r, baselineRun)
	if err != nil {
		return err
	}
	return fo.enforce(v, res)
}

// warnStoppedEarly tells the user on stderr that a candidate's run was cut
// short and therefore left unscored. Suppressed by --quiet.
func warnStoppedEarly(v *viper.Viper, name string, st *bench.StopInfo) {
	if v.GetBool("quiet") {
		return
	}
	_, _ = fmt.Fprintf(os.Stderr, "ben: candidate %q: %s\n", name, reporter.StopNote(st.Reason, st.NotRun))
}

// warnSkipped tells the user on stderr that eva skipped categories ben did
// not ask it to skip; the candidate is still scored on the categories that
// ran. Suppressed by --quiet.
func warnSkipped(v *viper.Viper, name string, cats []string) {
	if v.GetBool("quiet") {
		return
	}
	_, _ = fmt.Fprintf(os.Stderr, "ben: candidate %q: %s (preflight gate; scores cover only the categories that ran)\n", name, reporter.SkipNote(cats))
}

// resolveAdapter maps a candidate's adapter name to its implementation:
// built-ins first, then binary plugins from the registry. skill-prompt wraps
// whichever of those the candidate names as its inner adapter.
func resolveAdapter(name string, cli adapter.Adapter, reg *plugin.PluginRegistry) (adapter.Adapter, bool) {
	switch name {
	case "cli", "":
		return cli, true
	case "llm":
		return adapter.NewLLM(), true
	case "eva":
		return adapter.NewEva(), true
	case spec.AdapterSkillPrompt:
		return adapter.NewSkillPrompt(func(inner string) (adapter.Adapter, bool) {
			if inner == spec.AdapterSkillPrompt || inner == "eva" {
				return nil, false
			}
			return resolveAdapter(inner, cli, reg)
		}), true
	}
	return reg.LookupAdapter(name)
}

// runDryRun assembles a Plan describing what `ben run` would do without
// invoking adapters or persisting results. The plan lists each
// candidate as a "create" effect on the run record. The actual run-id
// is not generated during dry-run since no run is recorded.
func runDryRun(cmd *cobra.Command, v *viper.Viper, suitePath, taskDesc string, candidates, metricList []string, scorerStr string, sel candidateSelection, rf repeatFlags, fo *failOnPlan) error {
	if rf.repeat != nil && *rf.repeat < 1 {
		return output.UsageError("--repeat must be >= 1")
	}
	if suitePath != "" && taskDesc != "" {
		return output.UsageError("--suite and --task are mutually exclusive")
	}

	var s *spec.Spec
	if suitePath != "" {
		loaded, err := spec.Load(suitePath)
		if err != nil {
			return fmt.Errorf("load suite: %w", err)
		}
		s = loaded
	} else {
		normalized := make([]string, len(candidates))
		for i, c := range candidates {
			parts := strings.SplitN(c, "=", 3)
			normalized[i] = strings.Join(parts, ",")
		}
		ff := &spec.FromFlags{
			Task:       taskDesc,
			Candidates: normalized,
			Metrics:    metricList,
			Scorer:     scorerStr,
		}
		loaded, err := ff.ToSpec()
		if err != nil {
			return fmt.Errorf("build spec: %w", err)
		}
		s = loaded
	}
	if err := sel.apply(s); err != nil {
		return err
	}
	if err := rf.apply(s); err != nil {
		return err
	}
	collected := s.Metrics
	if len(collected) == 0 {
		for name := range metrics.All() {
			collected = append(collected, name)
		}
	}
	if err := fo.checkMetrics(collected); err != nil {
		return err
	}
	repeat, warmup := max(s.Repeat, 1), s.Warmup
	aggregate := s.Aggregate
	if aggregate == "" {
		aggregate = "mean"
	}

	effects := make([]cli.Effect, 0, len(s.Candidates)+1)
	effects = append(effects, cli.Effect{
		Kind:       "create",
		Target:     "run/<new-run-id>",
		Reversible: false,
		Detail:     fmt.Sprintf("suite=%q candidates=%d", s.Name, len(s.Candidates)),
	})
	for _, c := range s.Candidates {
		adapterName := c.Adapter
		if adapterName == "" {
			adapterName = "cli"
		}
		effects = append(effects, cli.Effect{
			Kind:       "execute",
			Target:     fmt.Sprintf("candidate/%s", c.Name),
			Reversible: true,
			Detail: fmt.Sprintf("adapter=%s cmd=%q executions=%d (warmup=%d + repeat=%d)",
				adapterName, c.Cmd, warmup+repeat, warmup, repeat),
		})
	}

	planArgs := map[string]any{
		"suite":  suitePath,
		"task":   taskDesc,
		"scorer": scorerStr,
		// Effective values (flags override suite), as ben run records them.
		"repeat":    repeat,
		"warmup":    warmup,
		"aggregate": aggregate,
	}
	if names := sel.selectedNames(s); names != nil {
		planArgs["candidate"] = names
	}
	if fo != nil {
		planArgs["fail_on"] = fo.exprs
		if fo.baselineID != "" {
			planArgs["baseline"] = fo.baselineID
		}
	}
	plan := cli.Plan{
		Command:     "ben run",
		Args:        planArgs,
		Effects:     effects,
		GeneratedAt: time.Now().UTC(),
	}

	format := v.GetString("format")
	if format == "" {
		format = output.Table
	}
	return output.RenderPlan(cmd.OutOrStdout(), format, plan)
}

// resolveDataDir checks for a project-local .ben/ dir first; falls back to xdg.DataDir.
func resolveDataDir() (string, error) {
	if fi, err := os.Stat(".ben"); err == nil && fi.IsDir() {
		return ".ben", nil
	}
	return xdg.DataDir("ben")
}
