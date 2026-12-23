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

package setup

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type recordedCall struct {
	name  string
	args  []string
	stdin string
}

type fakeRunner struct {
	calls           []recordedCall
	crontab         string
	schtasksOut     string
	schtasksErr     error
	launchctlOut    string
	launchctlStderr string
	launchctlErr    error
	failOn          string
}

func (f *fakeRunner) Run(_ context.Context, stdin string, name string, args ...string) (string, string, error) {
	f.calls = append(f.calls, recordedCall{name: name, args: append([]string(nil), args...), stdin: stdin})
	if f.failOn != "" && name == f.failOn {
		return "", "forced error", fmt.Errorf("command failed: %s", name)
	}
	if name == "launchctl" && len(args) >= 1 && args[0] == "print" {
		return f.launchctlOut, f.launchctlStderr, f.launchctlErr
	}
	if name == "crontab" && len(args) == 1 && args[0] == "-l" {
		return f.crontab, "", nil
	}
	if name == "crontab" && len(args) == 1 && args[0] == "-" {
		f.crontab = stdin
		return "", "", nil
	}
	if name == "schtasks" && len(args) > 0 {
		switch args[0] {
		case "/Create":
			st := "03:00:00"
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "/ST" {
					st = args[i+1] + ":00"
				}
			}
			f.schtasksOut = "TaskName: \\" + defaultWindowsTaskName + "\nStart Time: " + st + "\n"
			f.schtasksErr = nil
			return "SUCCESS", "", nil
		case "/Query":
			if f.schtasksErr != nil || f.schtasksOut == "" {
				return "", "ERROR: The system cannot find the file specified.", fmt.Errorf("exit 1")
			}
			return f.schtasksOut, "", nil
		case "/Delete":
			f.schtasksOut = ""
			return "SUCCESS", "", nil
		}
	}
	return "", "", nil
}

func isolateSetupEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PLUGIN_DATA", "")
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("MCP_APP_KIT_NODE_BIN", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	t.Setenv("GOOGLE_GENAI_USE_ENTERPRISE", "")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "")
	t.Setenv("GOOGLE_CLOUD_LOCATION", "")
}

func TestCheckDiagnostics(t *testing.T) {
	isolateSetupEnv(t)
	secretKey := "test-secret-value-do-not-leak"
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, ".env"), []byte("GEMINI_API_KEY="+secretKey+"\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	home := t.TempDir()
	okfDir := filepath.Join(home, ".agents", "dreams")
	brainDir := filepath.Join(home, ".gemini", "antigravity", "brain")

	if err := os.MkdirAll(okfDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(okfDir, "manifest.json"), []byte(`{"atlas":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Add 1 root human session and 1 subagent session under brainDir.
	rootTF := filepath.Join(brainDir, "sess-1", ".system_generated", "logs", "transcript_full.jsonl")
	subTF := filepath.Join(brainDir, "sess-sub", ".system_generated", "logs", "transcript_full.jsonl")
	for p, line := range map[string]string{
		rootTF: `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"hello"}` + "\n",
		subTF:  `{"step_index":0,"source":"SYSTEM","type":"USER_INPUT","content":"subagent"}` + "\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	runner := &fakeRunner{crontab: "0 3 * * * /usr/local/bin/dreams run # antigravity-dreams\n"}
	res := Check(context.Background(), Config{
		OKFDir:   okfDir,
		BrainDir: brainDir,
		BinPath:  "/usr/local/bin/dreams",
		DataDir:  dataDir,
		Runner:   runner,
		GOOS:     "linux",
		HomeDir:  home,
	})

	if !res.OK || !res.Auth.Configured {
		t.Fatalf("expected OK & Auth.Configured, got %+v", res)
	}
	if strings.Contains(res.Auth.Detail, secretKey) {
		t.Fatalf("Auth.Detail leaked raw API key!")
	}
	if !res.BrainDirExists || res.RootSessionCount != 1 {
		t.Fatalf("BrainDirExists=%v RootSessionCount=%d, want true, 1", res.BrainDirExists, res.RootSessionCount)
	}
	if !res.ManifestExists {
		t.Fatalf("expected ManifestExists=true")
	}
	if res.ScheduleStatus != "configured (crontab)" || res.ScheduleBackend != "crontab" {
		t.Fatalf("unexpected schedule status: %q backend=%q", res.ScheduleStatus, res.ScheduleBackend)
	}

	report := FormatCheckReport(res)
	if strings.Contains(report, secretKey) || !strings.Contains(report, "1 root session(s)") {
		t.Fatalf("unexpected report:\n%s", report)
	}

	// SkipSessionCount skips scanning brainDir transcripts while still checking BrainDirExists.
	fastRes := Check(context.Background(), Config{
		OKFDir:           okfDir,
		BrainDir:         brainDir,
		BinPath:          "/usr/local/bin/dreams",
		DataDir:          dataDir,
		Runner:           runner,
		GOOS:             "linux",
		HomeDir:          home,
		SkipSessionCount: true,
	})
	if !fastRes.BrainDirExists || fastRes.RootSessionCount != 0 {
		t.Fatalf("SkipSessionCount: BrainDirExists=%v RootSessionCount=%d, want true, 0", fastRes.BrainDirExists, fastRes.RootSessionCount)
	}
}

func TestInstallAndUninstallMacOSLaunchd(t *testing.T) {
	isolateSetupEnv(t)
	home := t.TempDir()
	dataDir := t.TempDir()
	okfDir := filepath.Join(home, ".agents", "dreams")
	binPath := "/usr/local/bin/dreams"
	runner := &fakeRunner{}

	msg, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    3,
		Minute:  15,
		OKFDir:  okfDir,
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "darwin",
		HomeDir: home,
		UID:     501,
	})
	if err != nil {
		t.Fatalf("InstallScheduleWith error: %v", err)
	}
	if !strings.Contains(msg, "03:15") {
		t.Fatalf("unexpected install message: %s", msg)
	}

	plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.antigravity.dreams.plist")
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	// Verify valid XML.
	var parsed any
	if err := xml.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid plist XML: %v\n%s", err, string(data))
	}
	if !strings.Contains(string(data), "<integer>3</integer>") || !strings.Contains(string(data), "<integer>15</integer>") {
		t.Fatalf("plist missing expected schedule time:\n%s", string(data))
	}
	if len(runner.calls) != 3 ||
		runner.calls[0].args[0] != "bootout" || runner.calls[0].args[1] != "gui/501/com.antigravity.dreams" ||
		runner.calls[1].args[0] != "bootout" || runner.calls[1].args[1] != "gui/501" ||
		runner.calls[2].args[0] != "bootstrap" {
		t.Fatalf("unexpected launchctl calls: %+v", runner.calls)
	}

	// Check detects configured launchd schedule.
	res := Check(context.Background(), Config{
		OKFDir:  okfDir,
		BinPath: binPath,
		DataDir: dataDir,
		Runner:  runner,
		GOOS:    "darwin",
		HomeDir: home,
	})
	if res.ScheduleBackend != "launchd" || res.SchedulePath != plistPath {
		t.Fatalf("Check did not detect launchd plist: %+v", res)
	}

	// Uninstall removes plist and calls launchctl bootout.
	umsg, err := UninstallScheduleWith(context.Background(), ScheduleOptions{
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "darwin",
		HomeDir: home,
		UID:     501,
	})
	if err != nil {
		t.Fatalf("UninstallScheduleWith error: %v", err)
	}
	if !strings.Contains(umsg, "Removed launchd schedule") {
		t.Fatalf("unexpected uninstall message: %s", umsg)
	}
	if _, err := os.Stat(plistPath); !os.IsNotExist(err) {
		t.Fatalf("plist should be deleted after uninstall")
	}
}

func TestInstallAndUninstallLinuxCrontab(t *testing.T) {
	isolateSetupEnv(t)
	runner := &fakeRunner{
		crontab: "0 1 * * * /usr/bin/backup\n15 2 * * * /old/dreams run # antigravity-dreams\n",
	}
	okfDir := "/tmp/my's dreams dir"
	binPath := "/usr/local/bin/dreams"

	msg, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    4,
		Minute:  30,
		OKFDir:  okfDir,
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "linux",
		HomeDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("InstallScheduleWith(linux) error: %v", err)
	}
	if !strings.Contains(msg, "04:30") {
		t.Fatalf("unexpected crontab install message: %s", msg)
	}
	if !strings.Contains(runner.crontab, "/usr/bin/backup") {
		t.Fatalf("existing crontab entry lost:\n%s", runner.crontab)
	}
	if strings.Contains(runner.crontab, "/old/dreams") {
		t.Fatalf("old dreams crontab entry was not replaced:\n%s", runner.crontab)
	}
	// Verify single-quote shell escaping for path with apostrophe and spaces.
	if !strings.Contains(runner.crontab, `'/tmp/my'\''s dreams dir'`) {
		t.Fatalf("crontab path not safely single-quoted:\n%s", runner.crontab)
	}

	// Reject newlines in paths.
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    4,
		Minute:  30,
		OKFDir:  "/tmp/bad\npath",
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "linux",
		HomeDir: t.TempDir(),
	}); err == nil {
		t.Fatalf("expected error for newline in okfDir")
	}

	// Uninstall removes dreams entry while keeping unrelated entries.
	if _, err := UninstallScheduleWith(context.Background(), ScheduleOptions{
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "linux",
		HomeDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("UninstallScheduleWith(linux) error: %v", err)
	}
	if strings.Contains(runner.crontab, crontabMarker) {
		t.Fatalf("dreams entry still present after uninstall:\n%s", runner.crontab)
	}
	if !strings.Contains(runner.crontab, "/usr/bin/backup") {
		t.Fatalf("unrelated crontab entry lost after uninstall:\n%s", runner.crontab)
	}
}

func TestInstallCheckAndUninstallWindowsSchtasks(t *testing.T) {
	isolateSetupEnv(t)
	runner := &fakeRunner{}
	okfDir := `C:\Users\dev\.agents\dreams`
	binPath := `C:\Users\dev\bin\dreams.exe`

	msg, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    3,
		Minute:  45,
		OKFDir:  okfDir,
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "windows",
		HomeDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("InstallScheduleWith(windows) error: %v", err)
	}
	if !strings.Contains(msg, "03:45") || !strings.Contains(msg, defaultWindowsTaskName) {
		t.Fatalf("unexpected schtasks install message: %s", msg)
	}

	res := Check(context.Background(), Config{
		OKFDir:  t.TempDir(),
		BinPath: binPath,
		DataDir: t.TempDir(),
		Runner:  runner,
		GOOS:    "windows",
		HomeDir: t.TempDir(),
	})
	if !res.ScheduleConfigured || res.ScheduleBackend != "schtasks" || res.ScheduleHour != 3 || res.ScheduleMinute != 45 {
		t.Fatalf("Check(windows) did not detect schtasks schedule: %+v", res)
	}

	umsg, err := UninstallScheduleWith(context.Background(), ScheduleOptions{
		BinPath: binPath,
		Runner:  runner,
		GOOS:    "windows",
		HomeDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("UninstallScheduleWith(windows) error: %v", err)
	}
	if !strings.Contains(umsg, "Removed Windows Task Scheduler") {
		t.Fatalf("unexpected schtasks uninstall message: %s", umsg)
	}
}

func TestScheduleViaLaunchMJSAndStandalone(t *testing.T) {
	isolateSetupEnv(t)
	fakeBin := t.TempDir()
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}
	fakeNode := filepath.Join(fakeBin, nodeName)
	if err := os.WriteFile(fakeNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake node: %v", err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	pluginRoot := t.TempDir()
	launchMJS := filepath.Join(pluginRoot, "bin", "launch.mjs")
	if err := os.MkdirAll(filepath.Dir(launchMJS), 0o755); err != nil {
		t.Fatalf("mkdir plugin bin: %v", err)
	}
	if err := os.WriteFile(launchMJS, []byte("// launcher\n"), 0o755); err != nil {
		t.Fatalf("write launch.mjs: %v", err)
	}
	versionedBin := filepath.Join(pluginRoot, "bin", "dreams-v0.1.3-darwin-arm64")

	// 1. Standalone binary mode (no env, no launch.mjs near binPath) -> uses binPath directly.
	t.Setenv("PLUGIN_ROOT", "")
	standaloneBin := filepath.Join(t.TempDir(), "dreams")
	prog, prefix := ResolveScheduleCommand(standaloneBin)
	if prog != standaloneBin || len(prefix) != 0 {
		t.Fatalf("standalone ResolveScheduleCommand = (%q, %v), want (%q, nil)", prog, prefix, standaloneBin)
	}

	// 2. Sibling/parent auto-discovery from binPath finds <pluginRoot>/bin/launch.mjs.
	prog, prefix = ResolveScheduleCommand(versionedBin)
	if prog != fakeNode || len(prefix) != 1 || prefix[0] != launchMJS {
		t.Fatalf("auto-discovered ResolveScheduleCommand = (%q, %v), want (%q, [%q])", prog, prefix, fakeNode, launchMJS)
	}

	// 3. Explicit PLUGIN_ROOT resolves launch.mjs even for unrelated binPath.
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	pluginData := t.TempDir()
	t.Setenv("PLUGIN_DATA", pluginData)

	// 3a. macOS launchd plist emits [node, launch.mjs, --okf-dir, okfDir, run], WorkingDirectory, PLUGIN_ROOT, and PLUGIN_DATA.
	home := t.TempDir()
	okfDir := filepath.Join(home, ".agents", "dreams")
	macRunner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    2,
		Minute:  45,
		OKFDir:  okfDir,
		BinPath: versionedBin,
		Runner:  macRunner,
		GOOS:    "darwin",
		HomeDir: home,
		UID:     501,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(darwin launch.mjs): %v", err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", defaultLaunchLabel+".plist")
	plistRaw, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	plistStr := string(plistRaw)
	var parsed any
	if err := xml.Unmarshal(plistRaw, &parsed); err != nil {
		t.Fatalf("invalid plist XML: %v\n%s", err, plistStr)
	}
	for _, want := range []string{
		"<string>" + fakeNode + "</string>",
		"<string>" + launchMJS + "</string>",
		"<string>--okf-dir</string>",
		"<string>" + okfDir + "</string>",
		"<string>run</string>",
		"<key>WorkingDirectory</key>\n\t<string>" + filepath.Dir(launchMJS) + "</string>",
		"<key>PLUGIN_ROOT</key>\n\t\t<string>" + pluginRoot + "</string>",
		"<key>PLUGIN_DATA</key>\n\t\t<string>" + pluginData + "</string>",
	} {
		if !strings.Contains(plistStr, want) {
			t.Errorf("macOS plist missing %q:\n%s", want, plistStr)
		}
	}
	if strings.Contains(plistStr, versionedBin) {
		t.Errorf("macOS plist should reference launch.mjs instead of versioned binary %q:\n%s", versionedBin, plistStr)
	}

	// 3b. Linux crontab quotes node, launch.mjs, and --data-dir before --okf-dir <okfDir> run.
	linuxRunner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    3,
		Minute:  20,
		OKFDir:  okfDir,
		BinPath: versionedBin,
		Runner:  linuxRunner,
		GOOS:    "linux",
		HomeDir: home,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(linux launch.mjs): %v", err)
	}
	wantCronPrefix := fmt.Sprintf("20 3 * * * %s %s --data-dir %s --okf-dir %s run >>", shellQuote(fakeNode), shellQuote(launchMJS), shellQuote(pluginData), shellQuote(okfDir))
	if !strings.Contains(linuxRunner.crontab, wantCronPrefix) {
		t.Errorf("crontab = %q, want prefix %q", linuxRunner.crontab, wantCronPrefix)
	}

	// 3c. Windows schtasks quotes node, launch.mjs, and --data-dir before --okf-dir in /TR.
	winRunner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    4,
		Minute:  10,
		OKFDir:  okfDir,
		BinPath: versionedBin,
		Runner:  winRunner,
		GOOS:    "windows",
		HomeDir: home,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(windows launch.mjs): %v", err)
	}
	wantTR := fmt.Sprintf(`"%s" "%s" --data-dir "%s" --okf-dir "%s" run`, fakeNode, launchMJS, pluginData, okfDir)
	foundTR := false
	for _, call := range winRunner.calls {
		for i := 0; i < len(call.args)-1; i++ {
			if call.args[i] == "/TR" && call.args[i+1] == wantTR {
				foundTR = true
			}
		}
	}
	if !foundTR {
		t.Errorf("windows schtasks /TR not %q; calls = %+v", wantTR, winRunner.calls)
	}
}

func TestResolveScheduleCommandPrefersMCPAppKitNodeBin(t *testing.T) {
	isolateSetupEnv(t)
	fakePathBin := t.TempDir()
	nodeName := "node"
	if runtime.GOOS == "windows" {
		nodeName = "node.exe"
	}
	pathNode := filepath.Join(fakePathBin, nodeName)
	if err := os.WriteFile(pathNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write path node: %v", err)
	}
	t.Setenv("PATH", fakePathBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	preferredDir := t.TempDir()
	preferredNode := filepath.Join(preferredDir, "custom-node")
	if err := os.WriteFile(preferredNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write preferred node: %v", err)
	}

	pluginRoot := t.TempDir()
	launchMJS := filepath.Join(pluginRoot, "bin", "launch.mjs")
	if err := os.MkdirAll(filepath.Dir(launchMJS), 0o755); err != nil {
		t.Fatalf("mkdir plugin bin: %v", err)
	}
	if err := os.WriteFile(launchMJS, []byte("// launcher\n"), 0o755); err != nil {
		t.Fatalf("write launch.mjs: %v", err)
	}
	versionedBin := filepath.Join(pluginRoot, "bin", "dreams-v0.2.1-darwin-arm64")

	t.Setenv("PLUGIN_ROOT", pluginRoot)
	t.Setenv("MCP_APP_KIT_NODE_BIN", preferredNode)

	prog, prefix := ResolveScheduleCommand(versionedBin)
	if prog != preferredNode || len(prefix) != 1 || prefix[0] != launchMJS {
		t.Fatalf("ResolveScheduleCommand with MCP_APP_KIT_NODE_BIN = (%q, %v), want (%q, [%q])", prog, prefix, preferredNode, launchMJS)
	}

	// Unexpanded placeholder or missing file falls back to PATH node.
	t.Setenv("MCP_APP_KIT_NODE_BIN", "${MCP_APP_KIT_NODE_BIN}")
	prog, prefix = ResolveScheduleCommand(versionedBin)
	if prog != pathNode || len(prefix) != 1 || prefix[0] != launchMJS {
		t.Fatalf("ResolveScheduleCommand with placeholder MCP_APP_KIT_NODE_BIN = (%q, %v), want (%q, [%q])", prog, prefix, pathNode, launchMJS)
	}

	t.Setenv("MCP_APP_KIT_NODE_BIN", filepath.Join(preferredDir, "missing-node"))
	prog, prefix = ResolveScheduleCommand(versionedBin)
	if prog != pathNode || len(prefix) != 1 || prefix[0] != launchMJS {
		t.Fatalf("ResolveScheduleCommand with missing MCP_APP_KIT_NODE_BIN = (%q, %v), want (%q, [%q])", prog, prefix, pathNode, launchMJS)
	}
}

func TestScheduleExplicitDataDirPropagation(t *testing.T) {
	isolateSetupEnv(t)
	t.Setenv("PLUGIN_DATA", "/env/fallback/should-not-win")

	explicitDataDir := "/custom/data's dir"
	home := t.TempDir()
	okfDir := filepath.Join(home, ".agents", "dreams")
	binPath := "/usr/local/bin/dreams"

	// 1. macOS launchd plist sets PLUGIN_DATA to explicit DataDir.
	macRunner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    5,
		Minute:  10,
		OKFDir:  okfDir,
		BinPath: binPath,
		DataDir: explicitDataDir,
		Runner:  macRunner,
		GOOS:    "darwin",
		HomeDir: home,
		UID:     501,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(darwin explicit DataDir): %v", err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", defaultLaunchLabel+".plist")
	plistRaw, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	plistStr := string(plistRaw)
	wantDataXML := "<key>PLUGIN_DATA</key>\n\t\t<string>" + xmlEscape(explicitDataDir) + "</string>"
	if !strings.Contains(plistStr, wantDataXML) {
		t.Errorf("macOS plist missing explicit PLUGIN_DATA %q:\n%s", wantDataXML, plistStr)
	}
	if strings.Contains(plistStr, "should-not-win") {
		t.Errorf("macOS plist should prefer explicit DataDir over env PLUGIN_DATA:\n%s", plistStr)
	}

	// 2. Linux crontab passes --data-dir <shellQuote(DataDir)> before --okf-dir.
	linuxRunner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    5,
		Minute:  10,
		OKFDir:  okfDir,
		BinPath: binPath,
		DataDir: explicitDataDir,
		Runner:  linuxRunner,
		GOOS:    "linux",
		HomeDir: home,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(linux explicit DataDir): %v", err)
	}
	wantCron := fmt.Sprintf("10 5 * * * %s --data-dir %s --okf-dir %s run >>", shellQuote(binPath), shellQuote(explicitDataDir), shellQuote(okfDir))
	if !strings.Contains(linuxRunner.crontab, wantCron) {
		t.Errorf("linux crontab = %q, want %q", linuxRunner.crontab, wantCron)
	}

	// 3. Windows schtasks passes --data-dir "<DataDir>" before --okf-dir and rejects quotes.
	winRunner := &fakeRunner{}
	winDataDir := `C:\Users\dev\AppData\Local\dreams`
	winOKFDir := `C:\Users\dev\.agents\dreams`
	winBin := `C:\Users\dev\bin\dreams.exe`
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    5,
		Minute:  10,
		OKFDir:  winOKFDir,
		BinPath: winBin,
		DataDir: winDataDir,
		Runner:  winRunner,
		GOOS:    "windows",
		HomeDir: home,
	}); err != nil {
		t.Fatalf("InstallScheduleWith(windows explicit DataDir): %v", err)
	}
	wantTR := fmt.Sprintf(`"%s" --data-dir "%s" --okf-dir "%s" run`, winBin, winDataDir, winOKFDir)
	foundTR := false
	for _, call := range winRunner.calls {
		for i := 0; i < len(call.args)-1; i++ {
			if call.args[i] == "/TR" && call.args[i+1] == wantTR {
				foundTR = true
			}
		}
	}
	if !foundTR {
		t.Errorf("windows schtasks /TR not %q; calls = %+v", wantTR, winRunner.calls)
	}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    5,
		Minute:  10,
		OKFDir:  winOKFDir,
		BinPath: winBin,
		DataDir: `C:\bad"dir`,
		Runner:  winRunner,
		GOOS:    "windows",
		HomeDir: home,
	}); err == nil {
		t.Errorf("expected error for double quote in Windows DataDir")
	}
}

func TestMacOSScheduleHealthDiagnostics(t *testing.T) {
	isolateSetupEnv(t)

	pluginRoot := t.TempDir()
	launchMJS := filepath.Join(pluginRoot, "bin", "launch.mjs")
	if err := os.MkdirAll(filepath.Dir(launchMJS), 0o755); err != nil {
		t.Fatalf("mkdir plugin bin: %v", err)
	}
	if err := os.WriteFile(launchMJS, []byte("// launcher\n"), 0o755); err != nil {
		t.Fatalf("write launch.mjs: %v", err)
	}
	versionedBin := filepath.Join(pluginRoot, "bin", "dreams-v0.2.3-darwin-arm64")

	writePlist := func(home, name string, progArgs []string) string {
		t.Helper()
		dir := filepath.Join(home, "Library", "LaunchAgents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir LaunchAgents: %v", err)
		}
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<plist version=\"1.0\"><dict>\n")
		sb.WriteString("<key>Label</key><string>" + strings.TrimSuffix(name, ".plist") + "</string>\n")
		sb.WriteString("<key>ProgramArguments</key><array>\n")
		for _, arg := range progArgs {
			sb.WriteString("<string>" + xmlEscape(arg) + "</string>\n")
		}
		sb.WriteString("</array>\n<key>StartCalendarInterval</key><dict><key>Hour</key><integer>3</integer><key>Minute</key><integer>0</integer></dict>\n</dict></plist>\n")
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
			t.Fatalf("write plist: %v", err)
		}
		return p
	}

	// 1. Healthy launchd job using bin/launch.mjs.
	{
		home := t.TempDir()
		writePlist(home, defaultLaunchLabel+".plist", []string{"/opt/homebrew/bin/node", launchMJS, "--okf-dir", filepath.Join(home, ".agents", "dreams"), "run"})
		runner := &fakeRunner{
			launchctlOut: "gui/501/com.antigravity.dreams = {\n\tstate = not running\n\tlast exit code = 0\n}\n",
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if !res.ScheduleConfigured || !res.ScheduleHealthy || res.ScheduleNeedsRepair || res.ScheduleExitCode != 0 || res.ScheduleHealthDetail != "Healthy" {
			t.Errorf("healthy case got %+v", res)
		}
	}

	// 2. Spawn failed + exit code 78 (EX_CONFIG).
	{
		home := t.TempDir()
		writePlist(home, defaultLaunchLabel+".plist", []string{"/opt/homebrew/bin/node", launchMJS, "run"})
		runner := &fakeRunner{
			launchctlOut: "gui/501/com.antigravity.dreams = {\n\tjob state = spawn failed\n\tlast exit code = 78: EX_CONFIG\n}\n",
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if res.ScheduleHealthy || !res.ScheduleNeedsRepair || res.ScheduleExitCode != 78 {
			t.Errorf("spawn failed 78 case got %+v", res)
		}
		if !strings.Contains(res.ScheduleHealthDetail, "78") || !strings.Contains(res.ScheduleHealthDetail, "EX_CONFIG") {
			t.Errorf("expected exit 78 + EX_CONFIG hint in detail, got: %q", res.ScheduleHealthDetail)
		}
	}

	// 3. Unloaded plist (launchctl print fails).
	{
		home := t.TempDir()
		writePlist(home, defaultLaunchLabel+".plist", []string{"/opt/homebrew/bin/node", launchMJS, "run"})
		runner := &fakeRunner{
			launchctlStderr: "Could not find service \"com.antigravity.dreams\" in domain for user gui: 501",
			launchctlErr:    fmt.Errorf("exit status 113"),
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if res.ScheduleHealthy || !res.ScheduleNeedsRepair || !strings.Contains(res.ScheduleHealthDetail, "not loaded") {
			t.Errorf("unloaded plist case got %+v", res)
		}
	}

	// 4. Stale direct-binary plist (launch.mjs exists, but plist invokes binary directly).
	{
		home := t.TempDir()
		writePlist(home, defaultLaunchLabel+".plist", []string{versionedBin, "run"})
		runner := &fakeRunner{
			launchctlOut: "gui/501/com.antigravity.dreams = {\n\tstate = not running\n\tlast exit code = (never exited)\n}\n",
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if res.ScheduleHealthy || !res.ScheduleNeedsRepair || !strings.Contains(res.ScheduleHealthDetail, "bin/launch.mjs") {
			t.Errorf("stale direct-binary plist case got %+v", res)
		}
	}

	// 5. Missing ProgramArguments (unparseable/corrupt plist) reports parse issue instead of direct binary.
	{
		home := t.TempDir()
		dir := filepath.Join(home, "Library", "LaunchAgents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir LaunchAgents: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, defaultLaunchLabel+".plist"), []byte("bplist00corrupt"), 0o600); err != nil {
			t.Fatalf("write corrupt plist: %v", err)
		}
		runner := &fakeRunner{
			launchctlOut: "gui/501/com.antigravity.dreams = {\n\tstate = not running\n\tlast exit code = 0\n}\n",
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if res.ScheduleHealthy || !res.ScheduleNeedsRepair || !strings.Contains(res.ScheduleHealthDetail, "missing ProgramArguments") {
			t.Errorf("corrupt plist case got %+v", res)
		}
	}

	// 6. Removed Homebrew Cellar node path is flagged proactively before 3 AM Exit 78.
	{
		home := t.TempDir()
		removedCellarNode := filepath.Join(t.TempDir(), "homebrew", "Cellar", "node", "25.0.0", "bin", "node")
		writePlist(home, defaultLaunchLabel+".plist", []string{removedCellarNode, launchMJS, "run"})
		runner := &fakeRunner{
			launchctlOut: "gui/501/com.antigravity.dreams = {\n\tstate = not running\n\tlast exit code = 0\n}\n",
		}
		res := Check(context.Background(), Config{
			OKFDir:  filepath.Join(home, ".agents", "dreams"),
			BinPath: versionedBin,
			DataDir: t.TempDir(),
			Runner:  runner,
			GOOS:    "darwin",
			HomeDir: home,
			UID:     501,
		})
		if res.ScheduleHealthy || !res.ScheduleNeedsRepair || !strings.Contains(res.ScheduleHealthDetail, "removed Homebrew Node") {
			t.Errorf("removed Cellar node case got %+v", res)
		}
	}
}

func TestNormalizeNodePathAndStrictLaunchMJSResolution(t *testing.T) {
	isolateSetupEnv(t)

	// 1. Homebrew Cellar node path normalizes to stable <prefix>/bin/node symlink.
	brewPrefix := t.TempDir()
	cellarNode := filepath.Join(brewPrefix, "Cellar", "node", "25.2.0", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(cellarNode), 0o755); err != nil {
		t.Fatalf("mkdir cellar node: %v", err)
	}
	if err := os.WriteFile(cellarNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write cellar node: %v", err)
	}
	stableNode := filepath.Join(brewPrefix, "bin", "node")
	if err := os.MkdirAll(filepath.Dir(stableNode), 0o755); err != nil {
		t.Fatalf("mkdir brew bin: %v", err)
	}
	if err := os.Symlink(cellarNode, stableNode); err != nil {
		t.Fatalf("symlink stable node: %v", err)
	}
	if got := normalizeNodePath(cellarNode); got != stableNode {
		t.Fatalf("normalizeNodePath(%q) = %q, want %q", cellarNode, got, stableNode)
	}

	// 2. Keg-only Homebrew Cellar formula normalizes to <prefix>/opt/<formula>/bin/node.
	kegPrefix := t.TempDir()
	kegCellarNode := filepath.Join(kegPrefix, "Cellar", "node@22", "22.14.0", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(kegCellarNode), 0o755); err != nil {
		t.Fatalf("mkdir keg cellar: %v", err)
	}
	if err := os.WriteFile(kegCellarNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write keg cellar node: %v", err)
	}
	kegOptNode := filepath.Join(kegPrefix, "opt", "node@22", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(kegOptNode), 0o755); err != nil {
		t.Fatalf("mkdir keg opt: %v", err)
	}
	if err := os.Symlink(kegCellarNode, kegOptNode); err != nil {
		t.Fatalf("symlink keg opt node: %v", err)
	}
	if got := normalizeNodePath(kegCellarNode); got != kegOptNode {
		t.Fatalf("normalizeNodePath(%q) = %q, want %q", kegCellarNode, got, kegOptNode)
	}

	// 3. When PATH is empty and MCP_APP_KIT_NODE_BIN is unset, macOS/Unix installer
	// locates Node from standard dirs (e.g. ~/homebrew/bin/node) instead of falling
	// back to a direct compiled binary.
	pluginRoot := t.TempDir()
	launchMJS := filepath.Join(pluginRoot, "bin", "launch.mjs")
	if err := os.MkdirAll(filepath.Dir(launchMJS), 0o755); err != nil {
		t.Fatalf("mkdir plugin bin: %v", err)
	}
	if err := os.WriteFile(launchMJS, []byte("// launcher\n"), 0o755); err != nil {
		t.Fatalf("write launch.mjs: %v", err)
	}
	versionedBin := filepath.Join(pluginRoot, "bin", "dreams-v0.3.1-darwin-arm64")

	home := t.TempDir()
	homeBrewNode := filepath.Join(home, "homebrew", "bin", "node")
	if err := os.MkdirAll(filepath.Dir(homeBrewNode), 0o755); err != nil {
		t.Fatalf("mkdir home brew bin: %v", err)
	}
	if err := os.WriteFile(homeBrewNode, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write home brew node: %v", err)
	}

	t.Setenv("PLUGIN_ROOT", pluginRoot)
	t.Setenv("MCP_APP_KIT_NODE_BIN", "")
	t.Setenv("PATH", "")

	runner := &fakeRunner{}
	if _, err := InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    3,
		Minute:  30,
		OKFDir:  filepath.Join(home, ".agents", "dreams"),
		BinPath: versionedBin,
		DataDir: t.TempDir(),
		Runner:  runner,
		GOOS:    "darwin",
		HomeDir: home,
		UID:     501,
	}); err != nil {
		t.Fatalf("InstallScheduleWith with standard-dir node failed: %v", err)
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", defaultLaunchLabel+".plist")
	plistBytes, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("read plist: %v", err)
	}
	plistStr := string(plistBytes)
	if !strings.Contains(plistStr, "<string>"+homeBrewNode+"</string>") || !strings.Contains(plistStr, "<string>"+launchMJS+"</string>") {
		t.Fatalf("expected plist to invoke %q and %q:\n%s", homeBrewNode, launchMJS, plistStr)
	}

	// 4. When bin/launch.mjs exists and Node.js is absent everywhere, InstallScheduleWith
	// fails fast instead of silently writing a direct-binary plist.
	origSearchDirs := standardNodeSearchDirs
	standardNodeSearchDirs = func(string) []string { return nil }
	t.Cleanup(func() { standardNodeSearchDirs = origSearchDirs })

	emptyHome := t.TempDir()
	_, err = InstallScheduleWith(context.Background(), ScheduleOptions{
		Hour:    3,
		Minute:  30,
		OKFDir:  filepath.Join(emptyHome, ".agents", "dreams"),
		BinPath: versionedBin,
		DataDir: t.TempDir(),
		Runner:  &fakeRunner{},
		GOOS:    "darwin",
		HomeDir: emptyHome,
		UID:     501,
	})
	if err == nil || !strings.Contains(err.Error(), "could not locate Node.js") {
		t.Fatalf("expected fail-fast Node.js error when launch.mjs exists, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(emptyHome, "Library", "LaunchAgents", defaultLaunchLabel+".plist")); !os.IsNotExist(statErr) {
		t.Fatalf("plist should not be written when Node.js resolution fails")
	}
}
