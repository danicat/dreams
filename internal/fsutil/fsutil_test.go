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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("root perm = %04o, want 0700", perm)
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
		if perm := st.Mode().Perm(); perm != 0o700 {
			t.Errorf("layer %q perm = %04o, want 0700", layer, perm)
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
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %04o, want 0600", perm)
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
	if perm := st.Mode().Perm(); perm != 0o600 {
		t.Errorf("perm = %04o, want 0600", perm)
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

	unlock1, err := fsutil.Lock(lockPath)
	if err != nil {
		t.Fatalf("first Lock failed: %v", err)
	}

	var acquired atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		unlock2, err := fsutil.Lock(lockPath)
		if err != nil {
			t.Errorf("second Lock failed: %v", err)
			return
		}
		acquired.Store(true)
		if err := unlock2(); err != nil {
			t.Errorf("second unlock failed: %v", err)
		}
	}()

	time.Sleep(50 * time.Millisecond)
	if acquired.Load() {
		t.Fatal("second lock acquired while first lock still held")
	}

	if err := unlock1(); err != nil {
		t.Fatalf("first unlock failed: %v", err)
	}
	// Double unlock must be safe and idempotent.
	if err := unlock1(); err != nil {
		t.Fatalf("second call to unlock1 failed: %v", err)
	}

	wg.Wait()
	if !acquired.Load() {
		t.Fatal("second lock was never acquired after first unlock")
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

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		secret string
	}{
		{"google_api_key", "key=AIzaSyD1234567890abcdefghij1234567890 done", "AIzaSyD1234567890abcdefghij1234567890"},
		{"openai_sk", "token sk-1234567890abcdefghij1234567890 ok", "sk-1234567890abcdefghij1234567890"},
		{"github_pat", "pat ghp_1234567890abcdefghij1234567890 ok", "ghp_1234567890abcdefghij1234567890"},
		{"oauth_ya29", "tok ya29.a0AfH6SMBx1234567890abcdef ok", "ya29.a0AfH6SMBx1234567890abcdef"},
		{"bearer", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig", "eyJhbGciOiJIUzI1NiJ9"},
		{"pem_block", "before\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----\nafter", "MIIEowIBAAKCAQEA"},
		{"env_key_val", "export GEMINI_API_KEY=supersecretvalue123", "supersecretvalue123"},
		{"google_key_kv", "GOOGLE_API_KEY=shortkey", "shortkey"},
		{"anthropic_key_kv", "ANTHROPIC_API_KEY=ant-secret-99999", "ant-secret-99999"},
		{"aws_secret_kv", "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCY"},
		{"x_goog_api_key", "X-GOOG-API-KEY: my-goog-secret-header", "my-goog-secret-header"},
		{"access_token_kv", "ACCESS_TOKEN=ya-custom-token-value", "ya-custom-token-value"},
		{"pem_generic", "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n-----END PRIVATE KEY-----", "MIIEvQIBADANBgkq"},
		{"url_query_key", "GET https://generativelanguage.googleapis.com/v1beta/models?key=secretQueryKey123&pageSize=10", "secretQueryKey123"},
		{"url_amp_key", "GET https://example.com/api?foo=1&key=ampSecretKey456", "ampSecretKey456"},
		{"password_kv", "PASSWORD: mysecretpass99", "mysecretpass99"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := fsutil.RedactSecrets(tc.input)
			if strings.Contains(out, tc.secret) {
				t.Errorf("secret %q leaked in output: %q", tc.secret, out)
			}
			if !strings.Contains(out, "[REDACTED]") {
				t.Errorf("expected [REDACTED] marker in output: %q", out)
			}
		})
	}

	safe := "normal log line with no secrets"
	if got := fsutil.RedactSecrets(safe); got != safe {
		t.Errorf("safe input modified: got %q, want %q", got, safe)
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
	if st, err := os.Stat(validFile); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("stat written file: err=%v perm=%v", err, st.Mode().Perm())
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
