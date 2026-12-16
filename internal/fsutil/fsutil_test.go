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
