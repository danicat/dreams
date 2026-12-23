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

// Package setup implements diagnostic checks and nightly schedule management
// (macOS launchd and Linux crontab) for Dreams.
package setup

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/danicat/dreams/internal/fsutil"
	"github.com/danicat/dreams/internal/transcript"
	"github.com/danicat/mcp-app-kit/auth"
)

const (
	scheduleTimeout        = 30 * time.Second
	defaultLaunchLabel     = "com.antigravity.dreams"
	defaultWindowsTaskName = "AntigravityDreams"
	crontabMarker          = "# antigravity-dreams"
)

var launchdExitCodeRe = regexp.MustCompile(`(?i)last exit code\s*=\s*(-?\d+)`)

// CmdRunner executes external system commands (launchctl, crontab).
// Injectable for unit testing.
type CmdRunner interface {
	Run(ctx context.Context, stdin string, name string, args ...string) (stdout string, stderr string, err error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, stdin string, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

// Config configures a setup diagnostic check.
type Config struct {
	OKFDir           string
	BrainDir         string
	BinPath          string
	DataDir          string
	AuthStore        *auth.Store
	Runner           CmdRunner
	GOOS             string
	HomeDir          string
	UID              int
	SkipSessionCount bool
}

// CheckResult holds structured setup diagnostics shared by `dreams setup --check`
// and MCP settings endpoints.
type CheckResult struct {
	OK                    bool        `json:"ok"`
	GoVersion             string      `json:"go_version"`
	BinPath               string      `json:"bin_path"`
	Auth                  auth.Status `json:"auth"`
	BrainDir              string      `json:"brain_dir"`
	BrainDirExists        bool        `json:"brain_dir_exists"`
	RootSessionCount      int         `json:"root_session_count"`
	OKFDir                string      `json:"okf_dir"`
	ManifestExists        bool        `json:"manifest_exists"`
	ScheduleConfigured    bool        `json:"schedule_configured"`
	ScheduleHour          int         `json:"schedule_hour"`
	ScheduleMinute        int         `json:"schedule_minute"`
	ScheduleStatus        string      `json:"schedule_status"`
	SchedulePath          string      `json:"schedule_path,omitempty"`
	ScheduleBackend       string      `json:"schedule_backend"`
	ScheduleHealthy       bool        `json:"schedule_healthy"`
	ScheduleExitCode      int         `json:"schedule_exit_code"`
	ScheduleNeedsRepair   bool        `json:"schedule_needs_repair"`
	ScheduleHealthDetail  string      `json:"schedule_health_detail,omitempty"`
}

// ScheduleOptions configures InstallScheduleWith / UninstallScheduleWith.
type ScheduleOptions struct {
	Hour    int
	Minute  int
	OKFDir  string
	BinPath string
	DataDir string
	Runner  CmdRunner
	GOOS    string
	HomeDir string
	UID     int
}

// Check inspects the Dreams runtime, Gemini/Vertex auth, transcript directory,
// manifest status, and OS scheduler configuration without leaking raw secrets.
func Check(ctx context.Context, cfg Config) CheckResult {
	goos := cfg.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := cfg.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	runner := cfg.Runner
	if runner == nil {
		runner = execRunner{}
	}
	binPath := cfg.BinPath
	if binPath == "" {
		if exe, err := os.Executable(); err == nil {
			binPath = exe
		}
	}

	var authStatus auth.Status
	if cfg.AuthStore != nil {
		authStatus = cfg.AuthStore.Settings().Auth
	} else if st, err := NewAuthStore(cfg.DataDir, nil, nil); err == nil {
		authStatus = st.Settings().Auth
	} else {
		authStatus = auth.Status{
			Configured: false,
			Backend:    auth.BackendNone,
			Detail:     fmt.Sprintf("Unable to read auth configuration: %v", err),
		}
	}

	brainExists := false
	rootSessions := 0
	if cfg.BrainDir != "" {
		if st, err := os.Stat(cfg.BrainDir); err == nil && st.IsDir() {
			brainExists = true
			if !cfg.SkipSessionCount {
				if found, err := transcript.DiscoverRootTranscripts(cfg.BrainDir, nil, nil); err == nil {
					rootSessions = len(found)
				}
			}
		}
	}

	manifestExists := false
	if cfg.OKFDir != "" {
		if st, err := os.Stat(filepath.Join(cfg.OKFDir, "manifest.json")); err == nil && !st.IsDir() {
			manifestExists = true
		}
	}

	backend := "crontab"
	schedConfigured := false
	schedHour := 3
	schedMinute := 0
	schedStatus := "not configured"
	schedPath := ""
	schedHealthy := false
	schedExitCode := 0
	schedNeedsRepair := false
	schedHealthDetail := ""

	uid := cfg.UID
	if uid <= 0 {
		uid = os.Getuid()
	}

	switch goos {
	case "darwin":
		backend = "launchd"
		if plistPath := managedMacOSPlistPath(home); isRegularFile(plistPath) {
			schedConfigured = true
			schedStatus = fmt.Sprintf("configured (%s)", filepath.Base(plistPath))
			schedPath = plistPath
			if h, m, ok := parsePlistScheduleTime(plistPath); ok {
				schedHour, schedMinute = h, m
			}
			schedHealthy, schedExitCode, schedNeedsRepair, schedHealthDetail = checkMacOSScheduleHealth(ctx, runner, uid, plistPath, binPath)
		}
	case "windows":
		backend = "schtasks"
		tctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
		defer cancel()
		stdout, _, err := runner.Run(tctx, "", "schtasks", "/Query", "/TN", defaultWindowsTaskName, "/FO", "LIST", "/V")
		if err == nil && strings.Contains(stdout, defaultWindowsTaskName) {
			schedConfigured = true
			schedStatus = "configured (schtasks)"
			if h, m, ok := parseSchtasksStartTime(stdout); ok {
				schedHour, schedMinute = h, m
			}
			schedHealthy = true
			schedHealthDetail = "Healthy"
		}
	default:
		tctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
		defer cancel()
		stdout, _, _ := runner.Run(tctx, "", "crontab", "-l")
		for _, line := range strings.Split(stdout, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			if strings.Contains(trimmed, crontabMarker) || (binPath != "" && strings.Contains(trimmed, binPath)) {
				schedConfigured = true
				schedStatus = "configured (crontab)"
				if h, m, ok := parseCrontabScheduleTime(trimmed); ok {
					schedHour, schedMinute = h, m
				}
				schedHealthy = true
				schedHealthDetail = "Healthy"
				break
			}
		}
	}

	return CheckResult{
		OK:                    authStatus.Configured,
		GoVersion:             runtime.Version(),
		BinPath:               binPath,
		Auth:                  authStatus,
		BrainDir:              cfg.BrainDir,
		BrainDirExists:        brainExists,
		RootSessionCount:      rootSessions,
		OKFDir:                cfg.OKFDir,
		ManifestExists:        manifestExists,
		ScheduleConfigured:    schedConfigured,
		ScheduleHour:          schedHour,
		ScheduleMinute:        schedMinute,
		ScheduleStatus:        schedStatus,
		SchedulePath:          schedPath,
		ScheduleBackend:       backend,
		ScheduleHealthy:       schedHealthy,
		ScheduleExitCode:      schedExitCode,
		ScheduleNeedsRepair:  schedNeedsRepair,
		ScheduleHealthDetail: schedHealthDetail,
	}
}

// FormatCheckReport formats a CheckResult into a readable plain-text summary.
func FormatCheckReport(res CheckResult) string {
	authState := "NEEDS SETUP"
	if res.Auth.Configured {
		authState = "OK"
	}
	brainState := "MISSING"
	if res.BrainDirExists {
		brainState = "OK"
	}
	bundleState := "EMPTY (run `dreams run --nap` to bootstrap)"
	if res.ManifestExists {
		bundleState = "READY"
	}
	lines := []string{
		"Dreams Setup Check:",
		fmt.Sprintf("  Runtime binary:   OK (%s, %s)", res.BinPath, res.GoVersion),
		fmt.Sprintf("  Gemini auth:      %s (%s)", authState, res.Auth.Detail),
		fmt.Sprintf("  Transcripts dir:  %s (%s, %d root session(s))", brainState, res.BrainDir, res.RootSessionCount),
		fmt.Sprintf("  Memory bundle:    %s (%s)", bundleState, res.OKFDir),
		fmt.Sprintf("  Nightly schedule: %s", res.ScheduleStatus),
	}
	if res.ScheduleConfigured && !res.ScheduleHealthy && res.ScheduleHealthDetail != "" {
		lines = append(lines, fmt.Sprintf("  Schedule health:  NEEDS REPAIR (%s)", res.ScheduleHealthDetail))
	}
	return strings.Join(lines, "\n")
}

// InstallSchedule installs a nightly schedule at hour:minute for okfDir and
// binPath using launchd on macOS, Task Scheduler on Windows, or user crontab on Linux.
func InstallSchedule(hour, minute int, okfDir, binPath string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    hour,
		Minute:  minute,
		OKFDir:  okfDir,
		BinPath: binPath,
		DataDir: DefaultPluginDataDir(),
		Runner:  execRunner{},
		GOOS:    runtime.GOOS,
		HomeDir: home,
		UID:     os.Getuid(),
	})
}

// InstallScheduleWith installs a nightly schedule using explicit options
// (including an injectable CmdRunner for unit testing).
func InstallScheduleWith(ctx context.Context, opts ScheduleOptions) (string, error) {
	if strings.TrimSpace(opts.BinPath) == "" {
		return "", fmt.Errorf("binary path is required")
	}
	if strings.TrimSpace(opts.OKFDir) == "" {
		return "", fmt.Errorf("okf directory is required")
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = DefaultPluginDataDir()
	}
	if hasNewline(opts.BinPath) || hasNewline(opts.OKFDir) || hasNewline(dataDir) {
		return "", fmt.Errorf("invalid newline in schedule path")
	}

	hour := clamp(opts.Hour, 0, 23)
	minute := clamp(opts.Minute, 0, 59)

	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
	}

	switch goos {
	case "darwin":
		return installMacOSSchedule(ctx, runner, home, opts.UID, hour, minute, opts.OKFDir, opts.BinPath, dataDir)
	case "windows":
		return installWindowsSchedule(ctx, runner, hour, minute, opts.OKFDir, opts.BinPath, dataDir)
	default:
		return installCrontabSchedule(ctx, runner, home, hour, minute, opts.OKFDir, opts.BinPath, dataDir)
	}
}

// UninstallSchedule removes the Dreams nightly schedule for binPath.
func UninstallSchedule(binPath string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return UninstallScheduleWith(context.Background(), ScheduleOptions{
		BinPath: binPath,
		Runner:  execRunner{},
		GOOS:    runtime.GOOS,
		HomeDir: home,
		UID:     os.Getuid(),
	})
}

// UninstallScheduleWith removes the Dreams nightly schedule using explicit
// options (including an injectable CmdRunner for unit testing).
func UninstallScheduleWith(ctx context.Context, opts ScheduleOptions) (string, error) {
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
	}

	switch goos {
	case "darwin":
		return uninstallMacOSSchedule(ctx, runner, home, opts.UID)
	case "windows":
		return uninstallWindowsSchedule(ctx, runner)
	default:
		return uninstallCrontabSchedule(ctx, runner)
	}
}

func installMacOSSchedule(
	ctx context.Context,
	runner CmdRunner,
	home string,
	uid int,
	hour, minute int,
	okfDir, binPath, dataDir string,
) (string, error) {
	plistPath := managedMacOSPlistPath(home)
	label := defaultLaunchLabel

	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return "", fmt.Errorf("create LaunchAgents directory: %w", err)
	}

	plistData, err := renderLaunchdPlist(label, binPath, okfDir, dataDir, home, hour, minute)
	if err != nil {
		return "", err
	}
	if err := fsutil.AtomicWrite(plistPath, plistData, 0o600); err != nil {
		return "", fmt.Errorf("write launchd plist %s: %w", plistPath, err)
	}

	domain := fmt.Sprintf("gui/%d", uid)
	serviceTarget := fmt.Sprintf("%s/%s", domain, label)
	bootoutLabelCtx, cancelLabel := context.WithTimeout(ctx, scheduleTimeout)
	_, _, _ = runner.Run(bootoutLabelCtx, "", "launchctl", "bootout", serviceTarget)
	cancelLabel()

	bootoutCtx, cancelOut := context.WithTimeout(ctx, scheduleTimeout)
	_, _, _ = runner.Run(bootoutCtx, "", "launchctl", "bootout", domain, plistPath)
	cancelOut()

	bootstrapCtx, cancelIn := context.WithTimeout(ctx, scheduleTimeout)
	defer cancelIn()
	_, stderr, err := runner.Run(bootstrapCtx, "", "launchctl", "bootstrap", domain, plistPath)
	if err != nil {
		return "", fmt.Errorf("launchctl bootstrap %s failed: %w (%s)", plistPath, err, strings.TrimSpace(stderr))
	}

	return fmt.Sprintf("Installed launchd schedule `%s` at %02d:%02d -> %s", label, hour, minute, plistPath), nil
}

func uninstallMacOSSchedule(ctx context.Context, runner CmdRunner, home string, uid int) (string, error) {
	plistPath := managedMacOSPlistPath(home)
	if _, err := os.Stat(plistPath); err != nil {
		if os.IsNotExist(err) {
			return fmt.Sprintf("No managed launchd plist found at %s", plistPath), nil
		}
		return "", err
	}

	domain := fmt.Sprintf("gui/%d", uid)
	bootoutCtx, cancel := context.WithTimeout(ctx, scheduleTimeout)
	defer cancel()
	_, _, _ = runner.Run(bootoutCtx, "", "launchctl", "bootout", domain, plistPath)

	if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("remove launchd plist %s: %w", plistPath, err)
	}
	return fmt.Sprintf("Removed launchd schedule: %s", plistPath), nil
}

func isRegularFile(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func resolveLaunchMJS(binPath string) (launchMJS, pluginRoot string) {
	if root := cleanEnv("PLUGIN_ROOT"); root != "" {
		cand := filepath.Join(root, "bin", "launch.mjs")
		if isRegularFile(cand) {
			return cand, root
		}
	}
	if strings.TrimSpace(binPath) != "" {
		binDir := filepath.Dir(binPath)
		parentRoot := filepath.Dir(binDir)
		if cand := filepath.Join(parentRoot, "bin", "launch.mjs"); isRegularFile(cand) {
			return cand, parentRoot
		}
		if cand := filepath.Join(binDir, "launch.mjs"); isRegularFile(cand) {
			return cand, binDir
		}
	}
	return "", ""
}

// standardNodeSearchDirs returns standard Unix/macOS directories where Node.js
// may live outside a minimal GUI PATH. Injectable for deterministic unit tests.
var standardNodeSearchDirs = func(home string) []string {
	var dirs []string
	if strings.TrimSpace(home) != "" {
		dirs = append(dirs,
			filepath.Join(home, "homebrew", "bin"),
			filepath.Join(home, ".local", "bin"),
		)
	}
	dirs = append(dirs,
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
	)
	return dirs
}

// normalizeNodePath replaces a versioned Homebrew Cellar path
// (e.g. <prefix>/Cellar/node/25.2.0/bin/node) with the stable Homebrew symlink
// (<prefix>/bin/node or <prefix>/opt/<formula>/bin/node) when present so
// scheduled jobs survive `brew upgrade node`.
func normalizeNodePath(nodePath string) string {
	trimmed := strings.TrimSpace(nodePath)
	if trimmed == "" {
		return ""
	}
	slashed := filepath.ToSlash(filepath.Clean(trimmed))
	const marker = "/Cellar/"
	idx := strings.Index(slashed, marker)
	if idx <= 0 {
		return trimmed
	}
	prefix := slashed[:idx]
	rest := strings.Split(slashed[idx+len(marker):], "/")
	// Expected: <formula>/<version>/bin/<binary>
	if len(rest) < 4 || rest[len(rest)-2] != "bin" {
		return trimmed
	}
	formula := rest[0]
	base := rest[len(rest)-1]
	if base != "node" && base != "node.exe" {
		return trimmed
	}
	candidates := []string{
		filepath.FromSlash(prefix + "/bin/" + base),
		filepath.FromSlash(prefix + "/opt/" + formula + "/bin/" + base),
	}
	for _, cand := range candidates {
		if isRegularFile(cand) {
			return cand
		}
	}
	return trimmed
}

func resolveNodeBinary(home, goos string) string {
	if nodePath := cleanEnv("MCP_APP_KIT_NODE_BIN"); nodePath != "" && isRegularFile(nodePath) {
		return normalizeNodePath(nodePath)
	}
	if nodePath, err := exec.LookPath("node"); err == nil && strings.TrimSpace(nodePath) != "" {
		return normalizeNodePath(nodePath)
	}
	if goos != "windows" {
		for _, dir := range standardNodeSearchDirs(home) {
			cand := filepath.Join(dir, "node")
			if isRegularFile(cand) {
				return normalizeNodePath(cand)
			}
		}
	}
	return ""
}

func resolveScheduleCommandStrict(binPath, home, goos string) (program string, prefixArgs []string, err error) {
	launchMJS, _ := resolveLaunchMJS(binPath)
	if launchMJS != "" {
		if nodePath := resolveNodeBinary(home, goos); nodePath != "" {
			return nodePath, []string{launchMJS}, nil
		}
		return "", nil, fmt.Errorf(
			"found %s but could not locate Node.js; install Node.js or run schedule setup via node bin/launch.mjs",
			launchMJS,
		)
	}
	return binPath, nil, nil
}

// ResolveScheduleCommand resolves the command executed by nightly OS schedulers.
// When Dreams is installed as a plugin with bin/launch.mjs, it prefers
// MCP_APP_KIT_NODE_BIN (when set to an existing regular file), then Node.js on
// PATH, then standard Homebrew/system locations, normalizing Homebrew Cellar
// paths to stable symlinks so scheduled jobs survive upgrades; otherwise it
// returns (binPath, nil).
func ResolveScheduleCommand(binPath string) (program string, prefixArgs []string) {
	home, _ := os.UserHomeDir()
	launchMJS, _ := resolveLaunchMJS(binPath)
	if launchMJS != "" {
		if nodePath := resolveNodeBinary(home, runtime.GOOS); nodePath != "" {
			return nodePath, []string{launchMJS}
		}
	}
	return binPath, nil
}

func installCrontabSchedule(ctx context.Context, runner CmdRunner, home string, hour, minute int, okfDir, binPath, dataDir string) (string, error) {
	program, prefixArgs, err := resolveScheduleCommandStrict(binPath, home, "linux")
	if err != nil {
		return "", err
	}
	if hasNewline(program) {
		return "", fmt.Errorf("invalid newline in schedule program path")
	}
	cmdParts := make([]string, 0, 1+len(prefixArgs)+2)
	cmdParts = append(cmdParts, shellQuote(program))
	for _, arg := range prefixArgs {
		if hasNewline(arg) {
			return "", fmt.Errorf("invalid newline in schedule argument path")
		}
		cmdParts = append(cmdParts, shellQuote(arg))
	}
	if dataDir != "" {
		if hasNewline(dataDir) {
			return "", fmt.Errorf("invalid newline in schedule data-dir path")
		}
		cmdParts = append(cmdParts, "--data-dir", shellQuote(dataDir))
	}

	listCtx, cancelList := context.WithTimeout(ctx, scheduleTimeout)
	curOut, _, _ := runner.Run(listCtx, "", "crontab", "-l")
	cancelList()

	kept := filterCrontabLines(curOut)
	logPath := filepath.Join(okfDir, "dream.log")
	cronLine := fmt.Sprintf(
		"%d %d * * * %s --okf-dir %s run >> %s 2>&1 %s",
		minute,
		hour,
		strings.Join(cmdParts, " "),
		shellQuote(okfDir),
		shellQuote(logPath),
		crontabMarker,
	)
	kept = append(kept, cronLine)
	payload := strings.Join(kept, "\n") + "\n"

	writeCtx, cancelWrite := context.WithTimeout(ctx, scheduleTimeout)
	defer cancelWrite()
	_, stderr, err := runner.Run(writeCtx, payload, "crontab", "-")
	if err != nil {
		return "", fmt.Errorf("install crontab failed: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return fmt.Sprintf("Installed crontab schedule at %02d:%02d: %s", hour, minute, cronLine), nil
}

func uninstallCrontabSchedule(ctx context.Context, runner CmdRunner) (string, error) {
	listCtx, cancelList := context.WithTimeout(ctx, scheduleTimeout)
	curOut, _, _ := runner.Run(listCtx, "", "crontab", "-l")
	cancelList()

	kept := filterCrontabLines(curOut)
	payload := ""
	if len(kept) > 0 {
		payload = strings.Join(kept, "\n") + "\n"
	}

	writeCtx, cancelWrite := context.WithTimeout(ctx, scheduleTimeout)
	defer cancelWrite()
	_, stderr, err := runner.Run(writeCtx, payload, "crontab", "-")
	if err != nil {
		return "", fmt.Errorf("uninstall crontab failed: %w (%s)", err, strings.TrimSpace(stderr))
	}
	return "Removed antigravity-dreams entry from user crontab.", nil
}

func managedMacOSPlistPath(home string) string {
	if strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, "Library", "LaunchAgents", defaultLaunchLabel+".plist")
}

func renderLaunchdPlist(label, binPath, okfDir, dataDir, home string, hour, minute int) ([]byte, error) {
	program, prefixArgs, err := resolveScheduleCommandStrict(binPath, home, "darwin")
	if err != nil {
		return nil, err
	}
	if hasNewline(program) {
		return nil, fmt.Errorf("invalid newline in schedule program path")
	}
	for _, arg := range prefixArgs {
		if hasNewline(arg) {
			return nil, fmt.Errorf("invalid newline in schedule argument path")
		}
	}

	pathParts := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "homebrew", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	}
	seen := make(map[string]struct{}, len(pathParts))
	for _, p := range pathParts {
		seen[p] = struct{}{}
	}
	for _, extra := range strings.Split(os.Getenv("PATH"), ":") {
		if extra == "" {
			continue
		}
		if _, ok := seen[extra]; !ok {
			seen[extra] = struct{}{}
			pathParts = append(pathParts, extra)
		}
	}

	logPath := filepath.Join(okfDir, "dream.log")
	workDir := filepath.Dir(binPath)
	var pluginRoot string
	if len(prefixArgs) > 0 {
		workDir = filepath.Dir(prefixArgs[0])
		_, pluginRoot = resolveLaunchMJS(binPath)
	}

	progArgs := make([]string, 0, 1+len(prefixArgs)+3)
	progArgs = append(progArgs, program)
	progArgs = append(progArgs, prefixArgs...)
	progArgs = append(progArgs, "--okf-dir", okfDir, "run")

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	sb.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	writePlistKeyString(&sb, "Label", label)
	sb.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, arg := range progArgs {
		sb.WriteString("\t\t<string>" + xmlEscape(arg) + "</string>\n")
	}
	sb.WriteString("\t</array>\n")
	writePlistKeyString(&sb, "WorkingDirectory", workDir)
	sb.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
	sb.WriteString("\t\t<key>HOME</key>\n\t\t<string>" + xmlEscape(home) + "</string>\n")
	sb.WriteString("\t\t<key>PATH</key>\n\t\t<string>" + xmlEscape(strings.Join(pathParts, ":")) + "</string>\n")
	if pluginRoot != "" {
		sb.WriteString("\t\t<key>PLUGIN_ROOT</key>\n\t\t<string>" + xmlEscape(pluginRoot) + "</string>\n")
	}
	if dataDir == "" {
		dataDir = DefaultPluginDataDir()
	}
	if dataDir != "" {
		sb.WriteString("\t\t<key>PLUGIN_DATA</key>\n\t\t<string>" + xmlEscape(dataDir) + "</string>\n")
	}
	sb.WriteString("\t</dict>\n")
	sb.WriteString("\t<key>StartCalendarInterval</key>\n\t<dict>\n")
	sb.WriteString("\t\t<key>Hour</key>\n\t\t<integer>" + strconv.Itoa(hour) + "</integer>\n")
	sb.WriteString("\t\t<key>Minute</key>\n\t\t<integer>" + strconv.Itoa(minute) + "</integer>\n")
	sb.WriteString("\t</dict>\n")
	writePlistKeyString(&sb, "StandardOutPath", logPath)
	writePlistKeyString(&sb, "StandardErrorPath", logPath)
	sb.WriteString("</dict>\n</plist>\n")
	return []byte(sb.String()), nil
}

func writePlistKeyString(sb *strings.Builder, key, val string) {
	sb.WriteString("\t<key>" + xmlEscape(key) + "</key>\n")
	sb.WriteString("\t<string>" + xmlEscape(val) + "</string>\n")
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func hasNewline(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func filterCrontabLines(raw string) []string {
	var kept []string
	for _, ln := range strings.Split(raw, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		if strings.Contains(ln, crontabMarker) {
			continue
		}
		kept = append(kept, ln)
	}
	return kept
}

func parsePlistScheduleTime(plistPath string) (hour, minute int, ok bool) {
	data, err := os.ReadFile(plistPath)
	if err != nil {
		return 0, 0, false
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		inKey      bool
		inInteger  bool
		currentKey string
		haveHour   bool
		haveMinute bool
		parsedHour int
		parsedMin  int
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				inKey = true
			case "integer":
				inInteger = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				inKey = false
			case "integer":
				inInteger = false
				currentKey = ""
			}
		case xml.CharData:
			val := strings.TrimSpace(string(t))
			if inKey {
				currentKey = val
			} else if inInteger {
				if n, err := strconv.Atoi(val); err == nil {
					switch currentKey {
					case "Hour":
						parsedHour = clamp(n, 0, 23)
						haveHour = true
					case "Minute":
						parsedMin = clamp(n, 0, 59)
						haveMinute = true
					}
				}
			}
		}
	}
	if haveHour || haveMinute {
		return parsedHour, parsedMin, true
	}
	return 0, 0, false
}

func checkMacOSScheduleHealth(
	ctx context.Context,
	runner CmdRunner,
	uid int,
	plistPath, binPath string,
) (healthy bool, exitCode int, needsRepair bool, detail string) {
	label, progArgs := parsePlistMetadata(plistPath)
	if label == "" {
		label = strings.TrimSuffix(filepath.Base(plistPath), ".plist")
	}

	missingProgArgs := len(progArgs) == 0
	missingCellarNode := len(progArgs) > 0 &&
		strings.Contains(filepath.ToSlash(progArgs[0]), "/Cellar/") &&
		!isRegularFile(progArgs[0])
	staleDirectBin := false
	if !missingProgArgs {
		if launchMJS, _ := resolveLaunchMJS(binPath); launchMJS != "" {
			hasLaunchMJS := false
			for _, arg := range progArgs {
				if strings.Contains(arg, "launch.mjs") {
					hasLaunchMJS = true
					break
				}
			}
			if !hasLaunchMJS {
				staleDirectBin = true
			}
		}
	}

	serviceTarget := fmt.Sprintf("gui/%d/%s", uid, label)
	tctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
	defer cancel()
	stdout, stderr, printErr := runner.Run(tctx, "", "launchctl", "print", serviceTarget)
	combined := stdout + "\n" + stderr
	low := strings.ToLower(combined)

	var (
		hasExitCode bool
		parsedCode  int
	)
	if m := launchdExitCodeRe.FindStringSubmatch(combined); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			hasExitCode = true
			parsedCode = n
		}
	}
	spawnFailed := strings.Contains(low, "job state = spawn failed") || strings.Contains(low, "needs lwcr update")

	if spawnFailed || (hasExitCode && parsedCode != 0) {
		switch {
		case parsedCode == 78:
			return false, parsedCode, true, "macOS launchd failed to start the nightly job (exit code 78: EX_CONFIG). Click Repair schedule to reinstall via bin/launch.mjs."
		case hasExitCode && parsedCode != 0:
			return false, parsedCode, true, fmt.Sprintf("macOS launchd failed to start the nightly job (exit code %d). Click Repair schedule to reinstall via bin/launch.mjs.", parsedCode)
		default:
			return false, 0, true, "macOS launchd failed to start the nightly job (spawn failed). Click Repair schedule to reinstall via bin/launch.mjs."
		}
	}
	if printErr != nil {
		return false, 0, true, "Nightly schedule file exists but is not loaded in macOS launchd. Click Repair schedule to reload it."
	}
	if missingProgArgs {
		return false, 0, true, "Nightly schedule plist could not be parsed (missing ProgramArguments). Click Repair schedule to rewrite it."
	}
	if missingCellarNode {
		return false, 0, true, fmt.Sprintf("Nightly schedule points to a removed Homebrew Node binary (%s). Click Repair schedule to update it.", progArgs[0])
	}
	if staleDirectBin {
		return false, 0, true, "Nightly schedule points directly to a compiled binary instead of bin/launch.mjs and can fail after rebuilds. Click Repair schedule to migrate it."
	}
	return true, 0, false, "Healthy"
}

func parsePlistMetadata(plistPath string) (label string, progArgs []string) {
	data, err := os.ReadFile(plistPath)
	if err != nil {
		return "", nil
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		inKey           bool
		inString        bool
		inProgArgsArray bool
		currentKey      string
		buf             strings.Builder
	)
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "key":
				inKey = true
				buf.Reset()
			case "array":
				if currentKey == "ProgramArguments" {
					inProgArgsArray = true
				}
			case "string":
				inString = true
				buf.Reset()
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				inKey = false
				currentKey = strings.TrimSpace(buf.String())
				buf.Reset()
			case "array":
				if inProgArgsArray {
					inProgArgsArray = false
					currentKey = ""
				}
			case "string":
				inString = false
				val := strings.TrimSpace(buf.String())
				buf.Reset()
				if inProgArgsArray {
					progArgs = append(progArgs, val)
				} else if currentKey == "Label" && label == "" {
					label = val
					currentKey = ""
				}
			}
		case xml.CharData:
			if inKey || inString {
				buf.Write(t)
			}
		}
	}
	return label, progArgs
}

func parseCrontabScheduleTime(line string) (hour, minute int, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 {
		return 0, 0, false
	}
	m, errM := strconv.Atoi(fields[0])
	h, errH := strconv.Atoi(fields[1])
	if errM != nil || errH != nil {
		return 0, 0, false
	}
	return clamp(h, 0, 23), clamp(m, 0, 59), true
}

func installWindowsSchedule(
	ctx context.Context,
	runner CmdRunner,
	hour, minute int,
	okfDir, binPath, dataDir string,
) (string, error) {
	program, prefixArgs, err := resolveScheduleCommandStrict(binPath, "", "windows")
	if err != nil {
		return "", err
	}
	if strings.Contains(program, `"`) || strings.Contains(okfDir, `"`) || hasNewline(program) {
		return "", fmt.Errorf("invalid double quote or newline in schedule path")
	}
	cmdParts := make([]string, 0, 1+len(prefixArgs)+1)
	cmdParts = append(cmdParts, fmt.Sprintf(`"%s"`, program))
	for _, arg := range prefixArgs {
		if strings.Contains(arg, `"`) || hasNewline(arg) {
			return "", fmt.Errorf("invalid double quote or newline in schedule path")
		}
		cmdParts = append(cmdParts, fmt.Sprintf(`"%s"`, arg))
	}
	if dataDir != "" {
		if strings.Contains(dataDir, `"`) || hasNewline(dataDir) {
			return "", fmt.Errorf("invalid double quote or newline in schedule path")
		}
		cmdParts = append(cmdParts, fmt.Sprintf(`--data-dir "%s"`, dataDir))
	}
	startTime := fmt.Sprintf("%02d:%02d", hour, minute)
	taskRun := fmt.Sprintf(`%s --okf-dir "%s" run`, strings.Join(cmdParts, " "), okfDir)

	tctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
	defer cancel()
	_, stderr, err := runner.Run(
		tctx, "", "schtasks",
		"/Create", "/F",
		"/SC", "DAILY",
		"/ST", startTime,
		"/TN", defaultWindowsTaskName,
		"/TR", taskRun,
	)
	if err != nil {
		return "", fmt.Errorf("schtasks /Create failed: %v (%s)", err, strings.TrimSpace(stderr))
	}
	return fmt.Sprintf("Installed Windows Task Scheduler job %s (daily at %s).", defaultWindowsTaskName, startTime), nil
}

func uninstallWindowsSchedule(ctx context.Context, runner CmdRunner) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, scheduleTimeout)
	defer cancel()
	_, stderr, err := runner.Run(tctx, "", "schtasks", "/Delete", "/F", "/TN", defaultWindowsTaskName)
	if err != nil {
		if strings.Contains(strings.ToLower(stderr), "cannot find") || strings.Contains(strings.ToLower(stderr), "does not exist") {
			return "No Dreams Windows Task Scheduler job found to remove.", nil
		}
		return "", fmt.Errorf("schtasks /Delete failed: %v (%s)", err, strings.TrimSpace(stderr))
	}
	return fmt.Sprintf("Removed Windows Task Scheduler job %s.", defaultWindowsTaskName), nil
}

func parseSchtasksStartTime(stdout string) (hour, minute int, ok bool) {
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(strings.ToLower(trimmed), "start time:") {
			continue
		}
		val := strings.TrimSpace(trimmed[len("start time:"):])
		// Handle "03:30:00", "3:30:00 AM", or "03:30".
		fields := strings.Fields(val)
		if len(fields) == 0 {
			continue
		}
		parts := strings.Split(fields[0], ":")
		if len(parts) < 2 {
			continue
		}
		h, errH := strconv.Atoi(parts[0])
		m, errM := strconv.Atoi(parts[1])
		if errH != nil || errM != nil {
			continue
		}
		if len(fields) >= 2 {
			ampm := strings.ToUpper(fields[1])
			if ampm == "PM" && h < 12 {
				h += 12
			} else if ampm == "AM" && h == 12 {
				h = 0
			}
		}
		return clamp(h, 0, 23), clamp(m, 0, 59), true
	}
	return 0, 0, false
}
