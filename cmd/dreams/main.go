// Copyright 2026 Daniela Petruzalek
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Command dreams is the Go CLI for the Dreams tri-memory consolidation engine.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"

	"github.com/danicat/dreams/internal/engine"
	"github.com/danicat/dreams/internal/hook"
	"github.com/danicat/dreams/internal/llm"
	"github.com/danicat/dreams/internal/mcpserver"
	"github.com/danicat/dreams/internal/setup"
	"github.com/danicat/dreams/internal/store"
	"github.com/danicat/dreams/internal/telemetry"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*s = append(*s, trimmed)
		}
	}
	return nil
}

func main() {
	os.Exit(runCLI(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func defaultOKFDir() string {
	if env := strings.TrimSpace(os.Getenv("DREAM_OKF_DIR")); env != "" {
		return expandHome(env)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agents", "dreams")
}

func defaultBrainDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity", "brain")
}

func expandHome(p string) string {
	if p == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func runCLI(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	rootFS := flag.NewFlagSet("dreams", flag.ContinueOnError)
	rootFS.SetOutput(stderr)

	okfDir := rootFS.String("okf-dir", defaultOKFDir(), "Path to Dream memory bundle (default: $DREAM_OKF_DIR or ~/.agents/dreams)")
	brainDir := rootFS.String("brain-dir", defaultBrainDir(), "Path to Antigravity brain directory")

	rootFS.Usage = func() {
		fmt.Fprintln(stderr, "Usage: dreams [--okf-dir PATH] [--brain-dir PATH] <command> [args]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Commands:")
		fmt.Fprintln(stderr, "  hook session-start   Run low-latency SessionStart hook")
		fmt.Fprintln(stderr, "  run                  Run Dream consolidation pipeline")
		fmt.Fprintln(stderr, "  recall               Search or browse consolidated memory cards")
		fmt.Fprintln(stderr, "  trace                Trace a card back to episodes and raw transcript turns")
		fmt.Fprintln(stderr, "  revive               Revive an archived card from graveyard/")
		fmt.Fprintln(stderr, "  stats                Show telemetry and pull-rate report")
		fmt.Fprintln(stderr, "  status               Show bundle health and validation checks")
		fmt.Fprintln(stderr, "  setup                Check prerequisites or manage nightly schedule")
		fmt.Fprintln(stderr, "  mcp                  Start Dreams MCP server over stdio")
	}

	if err := rootFS.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	rest := rootFS.Args()
	if len(rest) == 0 {
		rootFS.Usage()
		return 2
	}

	resolvedOKF := expandHome(*okfDir)
	resolvedBrain := expandHome(*brainDir)

	cmd := rest[0]
	cmdArgs := rest[1:]

	// Load ${PLUGIN_DATA}/.env (mode 0600) for all non-hook commands so GUI-launched
	// MCP servers, CLI runs, and nightly jobs share one update-safe credential file.
	if cmd != "hook" {
		_, _, _ = setup.LoadDotEnv()
	}

	switch cmd {
	case "hook":
		return cmdHook(cmdArgs, resolvedOKF, stdin, stdout, stderr)
	case "run":
		return cmdRun(ctx, cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "recall":
		return cmdRecall(cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "trace":
		return cmdTrace(cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "revive":
		return cmdRevive(cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "stats":
		return cmdStats(cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "status":
		return cmdStatus(cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "setup":
		return cmdSetup(ctx, cmdArgs, resolvedOKF, resolvedBrain, stdout, stderr)
	case "mcp":
		return cmdMCP(ctx, resolvedOKF, resolvedBrain, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", cmd)
		rootFS.Usage()
		return 2
	}
}

func cmdHook(args []string, okfDir string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "session-start" {
		fmt.Fprintln(stderr, "Usage: dreams hook session-start")
		return 2
	}
	if err := hook.RunSessionStart(stdin, stdout, okfDir); err != nil {
		fmt.Fprintf(stderr, "hook session-start error: %v\n", err)
		return 1
	}
	return 0
}

func cmdRun(ctx context.Context, args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	nap := fs.Bool("nap", false, "Run lightweight nap pass using nap model and skipping research")
	researchOnly := fs.Bool("research-only", false, "Run only Diamond 2 external research")
	noResearch := fs.Bool("no-research", false, "Skip Diamond 2 external research")
	reduceOnly := fs.Bool("reduce-only", false, "Skip Map phase and run Reduce phases only")
	spatialOnly := fs.Bool("spatial-only", false, "Run only the Spatial Reduce step")
	associativeOnly := fs.Bool("associative-only", false, "Run only the Associative Reduce step")
	syncOnly := fs.Bool("sync-only", false, "Rebuild manifest.json and index.md without LLM calls")
	manifestOnly := fs.Bool("manifest-only", false, "Rebuild manifest.json only without writing markdown or LLM calls")
	stepID := fs.String("step", "", "Run a single named pipeline step (map, spatial, associative, research_gate, research_search, research_deep, consolidate, research)")
	asOf := fs.String("as-of", "", "Override consolidation date (YYYY-MM-DD or RFC3339)")
	thinkingLevel := fs.String("thinking-level", "", "Thinking level (low, medium, high)")
	mapModel := fs.String("map-model", "", "Override model for Map step")
	spatialModel := fs.String("spatial-model", "", "Override model for Spatial step")
	associativeModel := fs.String("associative-model", "", "Override model for Associative step")
	researchModel := fs.String("research-model", "", "Override model for Research step")
	deepResearchAgent := fs.String("deep-research-agent", "", "Override Deep Research agent ID")
	maxDeepResearch := fs.Int("max-deep-research", 0, "Maximum Deep Research runs per cycle")
	workers := fs.Int("workers", 0, "Parallel Map worker count")
	dryRun := fs.Bool("dry-run", false, "Run without making live API calls or mutating state")

	var territories stringSliceFlag
	var sessions stringSliceFlag
	var excludeSessions stringSliceFlag
	fs.Var(&territories, "territories", "Comma-separated or repeatable territory slugs")
	fs.Var(&sessions, "sessions", "Comma-separated or repeatable session IDs")
	fs.Var(&excludeSessions, "exclude-session", "Session ID to exclude (repeatable)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *syncOnly || *manifestOnly {
		if *dryRun {
			manifest, err := store.BuildManifest(okfDir)
			if err != nil {
				fmt.Fprintf(stderr, "sync dry-run error: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "Dry run (%s): atlas=%d insights=%d graveyard=%d\n",
				modeLabel(*manifestOnly), len(manifest.Atlas), len(manifest.Insights), manifest.GraveyardCount)
			return 0
		}
		if err := store.EnsureBundle(okfDir); err != nil {
			fmt.Fprintf(stderr, "ensure bundle error: %v\n", err)
			return 1
		}
		manifest, err := store.RenderBundleViews(okfDir, !*manifestOnly)
		if err != nil {
			fmt.Fprintf(stderr, "render views error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Synced (%s): atlas=%d insights=%d graveyard=%d\n",
			modeLabel(*manifestOnly), len(manifest.Atlas), len(manifest.Insights), manifest.GraveyardCount)
		return 0
	}

	rc, err := setup.LoadRuntimeConfig(okfDir)
	if err != nil {
		fmt.Fprintf(stderr, "load runtime config error: %v\n", err)
		return 1
	}
	client, err := llm.NewClient(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "init llm client error: %v\n", err)
		return 1
	}

	eng, err := engine.New(engine.Config{
		OKFDir:      okfDir,
		BrainDir:    brainDir,
		ProjectsDir: rc.ProjectsDir,
		LLM:         client,
	})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	defaultRunModel := rc.DefaultModel
	if *nap && rc.NapModel != "" {
		defaultRunModel = rc.NapModel
	}
	if *thinkingLevel == "" {
		if *nap && rc.NapThinkingLevel != "" {
			*thinkingLevel = rc.NapThinkingLevel
		} else if rc.DefaultThinkingLevel != "" {
			*thinkingLevel = rc.DefaultThinkingLevel
		}
	}
	if *mapModel == "" {
		*mapModel = defaultRunModel
	}
	if *spatialModel == "" {
		*spatialModel = defaultRunModel
	}
	if *associativeModel == "" {
		*associativeModel = defaultRunModel
	}
	if *researchModel == "" {
		*researchModel = rc.DefaultModel
	}
	if *deepResearchAgent == "" {
		*deepResearchAgent = rc.DeepResearchAgent
	}

	excludeMap := make(map[string]bool, len(excludeSessions))
	for _, s := range excludeSessions {
		excludeMap[s] = true
	}

	// Pick model override for single-step or full runs.
	chosenStep := strings.TrimSpace(*stepID)
	if chosenStep == "" && *spatialOnly {
		chosenStep = engine.StepSpatial
	} else if chosenStep == "" && *associativeOnly {
		chosenStep = engine.StepAssociative
	}

	chosenModel := firstNonEmpty(*mapModel, *spatialModel, *associativeModel, *researchModel)
	switch chosenStep {
	case engine.StepMap:
		chosenModel = firstNonEmpty(*mapModel, chosenModel)
	case engine.StepSpatial:
		chosenModel = firstNonEmpty(*spatialModel, chosenModel)
	case engine.StepAssociative:
		chosenModel = firstNonEmpty(*associativeModel, chosenModel)
	case engine.StepResearch:
		chosenModel = firstNonEmpty(*researchModel, chosenModel)
	}

	onProgress := func(ev engine.ProgressEvent) {
		if ev.Message != "" {
			fmt.Fprintf(stderr, "[%s] %s\n", ev.Step, ev.Message)
		}
	}

	var report engine.RunReport
	if chosenStep != "" {
		report, err = eng.RunStep(ctx, chosenStep, engine.StepOpts{
			AsOf:              *asOf,
			Model:             chosenModel,
			ThinkingLevel:     *thinkingLevel,
			Workers:           *workers,
			MaxDeepResearch:   *maxDeepResearch,
			DeepResearchAgent: *deepResearchAgent,
			Territories:       territories,
			Sessions:          sessions,
			ExcludeSessions:   excludeMap,
			DryRun:            *dryRun,
		}, onProgress)
	} else {
		report, err = eng.Run(ctx, engine.RunOpts{
			AsOf:              *asOf,
			Model:             chosenModel,
			Nap:               *nap,
			NoResearch:        *noResearch,
			ReduceOnly:        *reduceOnly,
			ResearchOnly:      *researchOnly,
			Territories:       territories,
			Sessions:          sessions,
			ExcludeSessions:   excludeMap,
			Workers:           *workers,
			ThinkingLevel:     *thinkingLevel,
			MaxDeepResearch:   *maxDeepResearch,
			DeepResearchAgent: *deepResearchAgent,
			DryRun:            *dryRun,
		}, onProgress)
	}
	if err != nil {
		fmt.Fprintf(stderr, "run error: %v\n", err)
		return 1
	}

	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "encode report error: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(b))
	return 0
}

func cmdRecall(args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("recall", flag.ContinueOnError)
	fs.SetOutput(stderr)

	showAll := fs.Bool("all", false, "List all active cards across atlas and insights")
	territory := fs.String("territory", "", "Filter cards by territory slug")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	eng, err := engine.New(engine.Config{OKFDir: okfDir, BrainDir: brainDir})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	res, err := eng.Recall(query, *territory, *showAll)
	if err != nil {
		fmt.Fprintf(stderr, "recall error: %v\n", err)
		return 1
	}

	_ = telemetry.Append(okfDir, telemetry.Event{
		Event:     "recall",
		Mode:      res.Mode,
		Query:     res.Query,
		Territory: res.Territory,
		Hits:      res.Hits,
	})

	fmt.Fprintln(stdout, res.Text)
	return 0
}

func cmdTrace(args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trace", flag.ContinueOnError)
	fs.SetOutput(stderr)

	includeRaw := fs.Bool("raw", false, "Include raw transcript turns for each grounding episode")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	pos := fs.Args()
	if len(pos) == 0 {
		fmt.Fprintln(stderr, "Usage: dreams trace [--raw] <target>")
		return 2
	}
	target := pos[0]

	eng, err := engine.New(engine.Config{OKFDir: okfDir, BrainDir: brainDir})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	out, err := eng.Trace(target, *includeRaw)
	found := err == nil
	_ = telemetry.Append(okfDir, telemetry.Event{
		Event:  "trace",
		Target: target,
		Raw:    *includeRaw,
		Found:  &found,
	})
	if err != nil {
		fmt.Fprintf(stderr, "trace error: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, out)
	return 0
}

func cmdRevive(args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("revive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	pos := fs.Args()
	if len(pos) == 0 {
		fmt.Fprintln(stderr, "Usage: dreams revive <slug>")
		return 2
	}

	eng, err := engine.New(engine.Config{OKFDir: okfDir, BrainDir: brainDir})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	dest, err := eng.ReviveCard(pos[0], "", nil)
	if err != nil {
		fmt.Fprintf(stderr, "revive error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Revived %s -> %s\n", pos[0], dest)
	return 0
}

func cmdStats(args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)

	days := fs.Int("days", 30, "Lookback window in days")
	asJSON := fs.Bool("json", false, "Output raw JSON summary")
	noHarvest := fs.Bool("no-harvest", false, "Skip harvesting new transcript reads before summarizing")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	eng, err := engine.New(engine.Config{OKFDir: okfDir, BrainDir: brainDir})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	sum, report, err := eng.Stats(*days, !*noHarvest)
	if err != nil {
		fmt.Fprintf(stderr, "stats error: %v\n", err)
		return 1
	}

	if *asJSON {
		b, err := json.MarshalIndent(sum, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "encode stats json error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(b))
		return 0
	}

	fmt.Fprintln(stdout, report)
	return 0
}

func cmdStatus(args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)

	strict := fs.Bool("strict", false, "Exit with status 1 if any bundle validation issues are found")
	skipTranscriptCheck := fs.Bool("skip-transcript-check", false, "Skip checking that episode transcript paths exist on disk")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	eng, err := engine.New(engine.Config{OKFDir: okfDir, BrainDir: brainDir})
	if err != nil {
		fmt.Fprintf(stderr, "init engine error: %v\n", err)
		return 1
	}

	status, err := eng.Status()
	if err != nil {
		fmt.Fprintf(stderr, "status error: %v\n", err)
		return 1
	}

	issues, err := store.ValidateBundle(okfDir, !*skipTranscriptCheck)
	if err != nil {
		fmt.Fprintf(stderr, "validate bundle error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Dreams Status (%s)\n", status.OKFDir)
	fmt.Fprintf(stdout, "  Atlas:            %d\n", status.AtlasCount)
	fmt.Fprintf(stdout, "  Insights:         %d\n", status.InsightCount)
	fmt.Fprintf(stdout, "  Graveyard:        %d\n", status.GraveyardCount)
	fmt.Fprintf(stdout, "  Pending episodes: %d\n", status.PendingEpisodes)
	if status.LastRunAt != "" {
		fmt.Fprintf(stdout, "  Last run:         %s\n", status.LastRunAt)
	}
	fmt.Fprintf(stdout, "  Validation:       %d issue(s)\n", len(issues))
	for _, issue := range issues {
		fmt.Fprintf(stdout, "    - %s\n", issue)
	}

	if *strict && len(issues) > 0 {
		return 1
	}
	return 0
}

func cmdSetup(ctx context.Context, args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "auth" {
		return cmdSetupAuth(ctx, args[1:], okfDir, brainDir, stdout, stderr)
	}

	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(stderr)

	check := fs.Bool("check", false, "Run setup diagnostic checks (default)")
	installSched := fs.Bool("install-schedule", false, "Install nightly launchd (macOS), crontab (Linux), or Task Scheduler (Windows) job")
	uninstallSched := fs.Bool("uninstall-schedule", false, "Remove nightly schedule")
	hour := fs.Int("hour", 3, "Scheduled run hour (0-23)")
	minute := fs.Int("minute", 0, "Scheduled run minute (0-59)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "dreams"
	}

	if *uninstallSched {
		msg, err := setup.UninstallSchedule(binPath)
		if err != nil {
			fmt.Fprintf(stderr, "uninstall schedule error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, msg)
		return 0
	}

	if *installSched {
		if err := store.EnsureBundle(okfDir); err != nil {
			fmt.Fprintf(stderr, "ensure bundle error: %v\n", err)
			return 1
		}
		msg, err := setup.InstallSchedule(*hour, *minute, okfDir, binPath)
		if err != nil {
			fmt.Fprintf(stderr, "install schedule error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, msg)
		return 0
	}

	_ = *check // default action
	res := setup.Check(ctx, setup.Config{
		OKFDir:   okfDir,
		BrainDir: brainDir,
		BinPath:  binPath,
	})
	fmt.Fprintln(stdout, setup.FormatCheckReport(res))
	if !res.OK {
		return 1
	}
	return 0
}

func cmdSetupAuth(ctx context.Context, args []string, okfDir, brainDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup auth", flag.ContinueOnError)
	fs.SetOutput(stderr)

	showPath := fs.Bool("path", false, "Print resolved ${PLUGIN_DATA}/.env path")
	initTpl := fs.Bool("init", false, "Create a commented 0600 .env template if absent")
	enterprise := fs.String("enterprise", "", "Configure Gemini Enterprise (Google Cloud ADC) with Project ID")
	location := fs.String("location", "global", "Google Cloud location for Gemini Enterprise (default: global)")
	setSecret := fs.String("set-secret", "", "Prompt interactively (hidden input) for a secret variable and save to .env")
	check := fs.Bool("check", false, "Verify active credentials")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	switch {
	case *showPath:
		fmt.Fprintln(stdout, setup.DotEnvPath())
		return 0
	case *initTpl:
		p, _, err := setup.EnsureDotEnvTemplate()
		if err != nil {
			fmt.Fprintf(stderr, "init .env error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Initialized %s\n", p)
		return 0
	case strings.TrimSpace(*enterprise) != "":
		loc := strings.TrimSpace(*location)
		if fs.NArg() > 0 && strings.TrimSpace(fs.Arg(0)) != "" {
			loc = strings.TrimSpace(fs.Arg(0))
		}
		p, err := setup.WriteEnterpriseDotEnv(*enterprise, loc)
		if err != nil {
			fmt.Fprintf(stderr, "enterprise setup error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Saved Gemini Enterprise configuration to %s (project=%s, location=%s)\n", p, strings.TrimSpace(*enterprise), loc)
		home, _ := os.UserHomeDir()
		adcPath := filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
		if _, err := os.Stat(adcPath); err != nil && strings.TrimSpace(os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")) == "" {
			fmt.Fprintln(stdout, "Note: Application Default Credentials not found yet. Run: gcloud auth application-default login")
		}
		return 0
	case strings.TrimSpace(*setSecret) != "":
		varName := strings.TrimSpace(*setSecret)
		fd := int(os.Stdin.Fd())
		if !term.IsTerminal(fd) {
			fmt.Fprintln(stderr, "Error: --set-secret must be run interactively in your own terminal so secrets never pass through chat or command arguments.")
			return 2
		}
		fmt.Fprintf(stdout, "Enter value for %s (input hidden): ", varName)
		raw, err := term.ReadPassword(fd)
		fmt.Fprintln(stdout)
		if err != nil {
			fmt.Fprintf(stderr, "read secret error: %v\n", err)
			return 1
		}
		val := strings.TrimSpace(string(raw))
		for i := range raw {
			raw[i] = 0
		}
		if val == "" {
			fmt.Fprintln(stderr, "Error: empty value rejected; .env unchanged.")
			return 2
		}
		if varName == "GEMINI_API_KEY" || varName == "GOOGLE_API_KEY" {
			if _, err := setup.UpsertDotEnvVar("GOOGLE_GENAI_USE_ENTERPRISE", "false"); err != nil {
				fmt.Fprintf(stderr, "update .env error: %v\n", err)
				return 1
			}
			if _, err := setup.UpsertDotEnvVar("GOOGLE_GENAI_USE_VERTEXAI", "false"); err != nil {
				fmt.Fprintf(stderr, "update .env error: %v\n", err)
				return 1
			}
		}
		p, err := setup.UpsertDotEnvVar(varName, val)
		if err != nil {
			fmt.Fprintf(stderr, "save secret error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Saved %s to %s\n", varName, p)
		return 0
	case *check:
		return cmdSetup(ctx, []string{"--check"}, okfDir, brainDir, stdout, stderr)
	default:
		fs.Usage()
		return 2
	}
}

func cmdMCP(ctx context.Context, okfDir, brainDir string, stderr io.Writer) int {
	binPath, _ := os.Executable()
	if binPath == "" && len(os.Args) > 0 {
		binPath = os.Args[0]
	}
	srv, err := mcpserver.New(mcpserver.Config{
		OKFDir:   okfDir,
		BrainDir: brainDir,
		BinPath:  binPath,
	})
	if err != nil {
		fmt.Fprintf(stderr, "mcp init error: %v\n", err)
		return 1
	}
	if err := srv.RunStdio(ctx); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "mcp server error: %v\n", err)
		return 1
	}
	return 0
}

func modeLabel(manifestOnly bool) string {
	if manifestOnly {
		return "manifest-only"
	}
	return "sync-only"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
