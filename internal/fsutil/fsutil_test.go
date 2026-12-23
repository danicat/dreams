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

package fsutil_test

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/danicat/dreams/internal/fsutil"
)

func TestEnsureBundleDirs(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "dreams")
	layers := []string{"episodes", "atlas", "schemas", "discoveries", "graveyard", "promotions"}

	if err := fsutil.EnsureBundleDirs(root, layers); err != nil {
		t.Fatalf("EnsureBundleDirs failed: %v", err)
	}

	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("stat root: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o700 {
			t.Errorf("root perm = %04o, want 0700", perm)
		}
	}

	for _, layer := range layers {
		d := filepath.Join(root, layer)
		st, err := os.Stat(d)
		if err != nil {
			t.Fatalf("stat layer %q: %v", layer, err)
		}
		if !st.IsDir() {
			t.Errorf("layer %q is not a directory", layer)
		}
		if runtime.GOOS != "windows" {
			if perm := st.Mode().Perm(); perm != 0o700 {
				t.Errorf("layer %q perm = %04o, want 0700", layer, perm)
			}
		}
	}
}

func TestAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sub", "card.md")

	if err := fsutil.AtomicWrite(target, []byte("hello v1\n"), 0); err != nil {
		t.Fatalf("AtomicWrite v1 failed: %v", err)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Errorf("perm = %04o, want 0600", perm)
		}
	}

	if err := fsutil.AtomicWrite(target, []byte("hello v2\n"), 0o600); err != nil {
		t.Fatalf("AtomicWrite v2 failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(got) != "hello v2\n" {
		t.Errorf("got %q, want %q", string(got), "hello v2\n")
	}

	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected no leftover temp files, found %d entries", len(entries))
	}
}

func TestAppendJSONL(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "telemetry.jsonl")

	if err := fsutil.AppendJSONL(p, []string{`{"a":1}`, `{"a":2}` + "\n"}); err != nil {
		t.Fatalf("AppendJSONL first call failed: %v", err)
	}
	if err := fsutil.AppendJSONL(p, []string{`{"a":3}`}); err != nil {
		t.Fatalf("AppendJSONL second call failed: %v", err)
	}

	st, err := os.Stat(p)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Errorf("perm = %04o, want 0600", perm)
		}
	}

	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := "{\"a\":1}\n{\"a\":2}\n{\"a\":3}\n"
	if string(data) != want {
		t.Errorf("got %q, want %q", string(data), want)
	}
}

func TestLockExclusion(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), ".dream.lock")

	// Double unlock must be safe and idempotent.
	unlock1, err := fsutil.Lock(lockPath)
	if err != nil {
		t.Fatalf("first Lock failed: %v", err)
	}
	if err := unlock1(); err != nil {
		t.Fatalf("first unlock failed: %v", err)
	}
	if err := unlock1(); err != nil {
		t.Fatalf("second call to unlock1 failed: %v", err)
	}

	// Concurrent lockers must serialize with zero overlap inside the critical section.
	var active atomic.Int32
	var total atomic.Int32
	var wg sync.WaitGroup
	const workers = 4
	const iters = 5
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iters {
				unlock, err := fsutil.Lock(lockPath)
				if err != nil {
					t.Errorf("Lock failed: %v", err)
					return
				}
				if got := active.Add(1); got != 1 {
					t.Errorf("concurrent lock holders = %d, want 1", got)
				}
				runtime.Gosched()
				total.Add(1)
				active.Add(-1)
				if err := unlock(); err != nil {
					t.Errorf("unlock failed: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if got := total.Load(); got != workers*iters {
		t.Fatalf("completed critical sections = %d, want %d", got, workers*iters)
	}
}

func TestOpenRootResolvesSymlinks(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	if err := os.MkdirAll(realDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "note.md"), []byte("ok"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	linkDir := filepath.Join(base, "link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	root, err := fsutil.OpenRoot(linkDir)
	if err != nil {
		t.Fatalf("OpenRoot via symlink failed: %v", err)
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile("note.md")
	if err != nil {
		t.Fatalf("root.ReadFile failed: %v", err)
	}
	if string(data) != "ok" {
		t.Errorf("got %q, want %q", string(data), "ok")
	}

	if _, err := root.ReadFile("../real/note.md"); err == nil {
		t.Error("expected traversal outside os.Root to fail")
	}
}

func TestAtomicWriteInRootAndVerifyFileInRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "bundle")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}

	// 1. Normal nested write creates rootDir + parent subdirs and writes with mode 0600.
	if err := fsutil.AtomicWriteInRoot(root, "insights/nested/new-card.md", []byte("ok\n"), 0o600); err != nil {
		t.Fatalf("AtomicWriteInRoot valid nested path failed: %v", err)
	}
	validFile := filepath.Join(root, "insights", "nested", "new-card.md")
	got, err := os.ReadFile(validFile)
	if err != nil || string(got) != "ok\n" {
		t.Fatalf("read written file: data=%q err=%v", string(got), err)
	}
	st, err := os.Stat(validFile)
	if err != nil {
		t.Fatalf("stat written file: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("stat written file: perm=%v, want 0600", st.Mode().Perm())
	}

	// Overwrite existing file atomically with no leftover temp files.
	if err := fsutil.AtomicWriteInRoot(root, "insights/nested/new-card.md", []byte("v2\n"), 0o600); err != nil {
		t.Fatalf("AtomicWriteInRoot overwrite failed: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(validFile))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 entry without temp files, got %d (err=%v)", len(entries), err)
	}

	// VerifyFileInRoot passes for the existing contained file.
	if err := fsutil.VerifyFileInRoot(root, validFile); err != nil {
		t.Fatalf("VerifyFileInRoot valid file failed: %v", err)
	}

	// 2. Reject invalid relative paths in AtomicWriteInRoot.
	badWrites := []struct {
		name string
		root string
		rel  string
	}{
		{"empty_root", "", "insights/a.md"},
		{"empty_rel", root, ""},
		{"null_root", root + "\x00", "insights/a.md"},
		{"null_rel", root, "insights/bad\x00.md"},
		{"leading_slash", root, "/etc/passwd"},
		{"leading_backslash", root, `\etc\passwd`},
		{"backslash_in_rel", root, `insights\a.md`},
		{"dot", root, "."},
		{"dot_slash", root, "./"},
		{"dotdot", root, ".."},
		{"dotdot_prefix", root, "../outside/pwn.md"},
		{"dotdot_middle", root, "insights/../../outside/pwn.md"},
		{"dotdot_collapsing", root, "insights/../atlas/a.md"},
	}
	for _, tc := range badWrites {
		t.Run("write_"+tc.name, func(t *testing.T) {
			if err := fsutil.AtomicWriteInRoot(tc.root, tc.rel, []byte("nope"), 0o600); err == nil {
				t.Errorf("expected AtomicWriteInRoot(%q, %q) to fail", tc.root, tc.rel)
			}
		})
	}

	// 3. Symlinked subdir escape must be rejected by os.Root.
	escDir := filepath.Join(root, "escape_dir")
	if err := os.Symlink(outside, escDir); err != nil {
		t.Fatalf("symlink escape_dir: %v", err)
	}
	if err := fsutil.AtomicWriteInRoot(root, "escape_dir/deep/pwn.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot via symlinked subdir escape to fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "deep", "pwn.md")); !os.IsNotExist(err) {
		t.Fatal("AtomicWriteInRoot wrote outside root via symlinked subdir!")
	}

	// 4. Relative-symlink inside symlinked subdir escape must be rejected.
	realSub := filepath.Join(root, "real_sub")
	if err := os.MkdirAll(realSub, 0o700); err != nil {
		t.Fatalf("mkdir real_sub: %v", err)
	}
	if err := os.Symlink("../../outside", filepath.Join(realSub, "rel_esc")); err != nil {
		t.Fatalf("symlink rel_esc: %v", err)
	}
	if err := os.Symlink("real_sub", filepath.Join(root, "sub_link")); err != nil {
		t.Fatalf("symlink sub_link: %v", err)
	}
	if err := fsutil.AtomicWriteInRoot(root, "sub_link/rel_esc/pwn2.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot via relative symlink inside symlinked subdir to fail")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwn2.md")); !os.IsNotExist(err) {
		t.Fatal("AtomicWriteInRoot wrote outside root via relative symlink!")
	}

	// 5. Broken symlink escape (both file and directory) must be rejected.
	brokenFileLink := filepath.Join(root, "insights", "broken.md")
	if err := os.Symlink(filepath.Join(outside, "missing-target.md"), brokenFileLink); err != nil {
		t.Fatalf("symlink broken.md: %v", err)
	}
	if err := fsutil.AtomicWriteInRoot(root, "insights/broken.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot on broken symlink file escape to fail")
	}
	brokenDirLink := filepath.Join(root, "broken_dir")
	if err := os.Symlink(filepath.Join(outside, "missing-dir"), brokenDirLink); err != nil {
		t.Fatalf("symlink broken_dir: %v", err)
	}
	if err := fsutil.AtomicWriteInRoot(root, "broken_dir/pwn3.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot through broken symlink dir escape to fail")
	}

	// 6. VerifyFileInRoot rejections: empty, null, root itself, dir, traversal, symlink escapes, broken symlink.
	outsideFile := filepath.Join(outside, "secret.jsonl")
	if err := os.WriteFile(outsideFile, []byte("secret\n"), 0o600); err != nil {
		t.Fatalf("write outsideFile: %v", err)
	}
	escapeFileLink := filepath.Join(root, "insights", "link-to-secret.jsonl")
	if err := os.Symlink(outsideFile, escapeFileLink); err != nil {
		t.Fatalf("symlink link-to-secret: %v", err)
	}

	badVerify := []struct {
		name   string
		root   string
		target string
	}{
		{"empty_root", "", validFile},
		{"empty_target", root, ""},
		{"null_root", root + "\x00", validFile},
		{"null_target", root, filepath.Join(root, "insights", "bad\x00.md")},
		{"root_itself", root, root},
		{"directory_inside_root", root, filepath.Join(root, "insights")},
		{"missing_file_inside_root", root, filepath.Join(root, "insights", "does-not-exist.md")},
		{"dotdot_escape", root, filepath.Join(root, "..", "outside", "secret.jsonl")},
		{"outside_file", root, outsideFile},
		{"symlink_file_escape", root, escapeFileLink},
		{"symlink_dir_escape", root, filepath.Join(escDir, "secret.jsonl")},
		{"broken_symlink_escape", root, brokenFileLink},
	}
	for _, tc := range badVerify {
		t.Run("verify_"+tc.name, func(t *testing.T) {
			if err := fsutil.VerifyFileInRoot(tc.root, tc.target); err == nil {
				t.Errorf("expected VerifyFileInRoot(%q, %q) to fail", tc.root, tc.target)
			}
		})
	}
}

func TestAtomicWriteInRootRejectsPluginRoot(t *testing.T) {
	base := t.TempDir()
	pluginRoot := filepath.Join(base, "plugin")
	if err := os.MkdirAll(pluginRoot, 0o700); err != nil {
		t.Fatalf("mkdir pluginRoot: %v", err)
	}
	t.Setenv("PLUGIN_ROOT", pluginRoot)

	if err := fsutil.AtomicWriteInRoot(pluginRoot, "tamper.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot directly inside PLUGIN_ROOT to fail")
	}
	if _, err := os.Stat(filepath.Join(pluginRoot, "tamper.md")); !os.IsNotExist(err) {
		t.Fatal("file should not have been created inside PLUGIN_ROOT")
	}

	nestedInPlugin := filepath.Join(pluginRoot, "nested", "bundle")
	if err := fsutil.AtomicWriteInRoot(nestedInPlugin, "insights/tamper.md", []byte("nope"), 0o600); err == nil {
		t.Fatal("expected AtomicWriteInRoot in subdirectory of PLUGIN_ROOT to fail")
	}
	if _, err := os.Stat(nestedInPlugin); !os.IsNotExist(err) {
		t.Fatal("subdirectory should not have been created inside PLUGIN_ROOT")
	}

	// Sibling directory outside PLUGIN_ROOT remains writable.
	otherRoot := filepath.Join(base, "data")
	if err := fsutil.AtomicWriteInRoot(otherRoot, "insights/ok.md", []byte("ok\n"), 0o600); err != nil {
		t.Fatalf("expected AtomicWriteInRoot outside PLUGIN_ROOT to succeed, got: %v", err)
	}
}

func TestFsutilEdgeCasesAndSymlinkedRootVerify(t *testing.T) {
	base := t.TempDir()

	// Empty path validations fail fast.
	if err := fsutil.EnsureBundleDirs("", []string{"atlas"}); err == nil {
		t.Error("expected EnsureBundleDirs('') to fail")
	}
	if err := fsutil.AtomicWrite("", []byte("x"), 0o600); err == nil {
		t.Error("expected AtomicWrite('') to fail")
	}
	if err := fsutil.AppendJSONL("", []string{"a"}); err == nil {
		t.Error("expected AppendJSONL('') to fail")
	}
	if _, err := fsutil.Lock(""); err == nil {
		t.Error("expected Lock('') to fail")
	}
	if _, err := fsutil.OpenRoot(""); err == nil {
		t.Error("expected OpenRoot('') to fail")
	}

	// EnsureBundleDirs skips empty layer names cleanly.
	bundle := filepath.Join(base, "b")
	if err := fsutil.EnsureBundleDirs(bundle, []string{"", "atlas", ""}); err != nil {
		t.Fatalf("EnsureBundleDirs with empty layer: %v", err)
	}
	if st, err := os.Stat(filepath.Join(bundle, "atlas")); err != nil || !st.IsDir() {
		t.Fatalf("expected atlas dir created, err=%v", err)
	}

	// AppendJSONL with empty lines is a no-op and does not create the file.
	noopLog := filepath.Join(base, "noop.jsonl")
	if err := fsutil.AppendJSONL(noopLog, nil); err != nil {
		t.Fatalf("AppendJSONL(nil): %v", err)
	}
	if _, err := os.Stat(noopLog); !os.IsNotExist(err) {
		t.Fatalf("expected noop.jsonl not to be created")
	}

	// AtomicWriteInRoot defaults perm==0 to 0600 and supports top-level files (dir==".").
	if err := fsutil.AtomicWriteInRoot(bundle, "index.md", []byte("root doc\n"), 0); err != nil {
		t.Fatalf("AtomicWriteInRoot top-level perm=0: %v", err)
	}
	topFile := filepath.Join(bundle, "index.md")
	st, err := os.Stat(topFile)
	if err != nil {
		t.Fatalf("stat index.md: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("index.md perm = %04o, want 0600", st.Mode().Perm())
	}

	// VerifyFileInRoot succeeds when rootDir is accessed via a symlink (absRoot != r.Name()).
	linkBundle := filepath.Join(base, "bundle-link")
	if err := os.Symlink(bundle, linkBundle); err != nil {
		t.Fatalf("symlink bundle: %v", err)
	}
	if err := fsutil.VerifyFileInRoot(linkBundle, filepath.Join(linkBundle, "index.md")); err != nil {
		t.Errorf("VerifyFileInRoot(linkBundle, linkBundle/index.md): %v", err)
	}
	if err := fsutil.VerifyFileInRoot(linkBundle, topFile); err != nil {
		t.Errorf("VerifyFileInRoot(linkBundle, realBundle/index.md): %v", err)
	}
	if err := fsutil.VerifyFileInRoot(bundle, filepath.Join(linkBundle, "index.md")); err != nil {
		t.Errorf("VerifyFileInRoot(realBundle, linkBundle/index.md): %v", err)
	}
}
