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

// Package fsutil provides atomic filesystem operations, advisory file locking,
// symlink-safe os.Root opening, and secret redaction for Dreams.
package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// EnsureBundleDirs creates root and every listed layer subdirectory with 0700 permissions.
func EnsureBundleDirs(root string, layers []string) error {
	if root == "" {
		return errors.New("ensure bundle dirs: root path is empty")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("create bundle root %q: %w", root, err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return fmt.Errorf("chmod bundle root %q: %w", root, err)
	}
	for _, layer := range layers {
		if layer == "" {
			continue
		}
		dir := filepath.Join(root, layer)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create bundle layer %q: %w", dir, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return fmt.Errorf("chmod bundle layer %q: %w", dir, err)
		}
	}
	return nil
}

// AtomicWrite writes data to a temporary file in the same directory as path,
// sets permissions (defaulting to 0600 when perm is 0), syncs it to disk, and
// atomically renames it into place.
func AtomicWrite(path string, data []byte, perm os.FileMode) error {
	if path == "" {
		return errors.New("atomic write: path is empty")
	}
	if perm == 0 {
		perm = 0o600
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create parent dir %q: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file in %q: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file %q: %w", tmpName, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp file %q: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp file %q: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp file %q: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename %q to %q: %w", tmpName, path, err)
	}
	return nil
}

// AppendJSONL appends lines to path using O_WRONLY|O_CREATE|O_APPEND with mode 0600.
// Lines without a trailing newline receive one automatically.
func AppendJSONL(path string, lines []string) error {
	if path == "" {
		return errors.New("append jsonl: path is empty")
	}
	if len(lines) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create parent dir for %q: %w", path, err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %q for append: %w", path, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod %q: %w", path, err)
	}
	for _, line := range lines {
		if !strings.HasSuffix(line, "\n") {
			line += "\n"
		}
		if _, err := f.WriteString(line); err != nil {
			_ = f.Close()
			return fmt.Errorf("append line to %q: %w", path, err)
		}
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync %q: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %q: %w", path, err)
	}
	return nil
}

// Lock acquires an advisory exclusive flock on lockPath and returns an idempotent
// unlock function that releases the lock and closes the file descriptor.
func Lock(lockPath string) (unlock func() error, err error) {
	if lockPath == "" {
		return nil, errors.New("lock: path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("create lock parent dir for %q: %w", lockPath, err)
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %q: %w", lockPath, err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %q: %w", lockPath, err)
	}

	var once sync.Once
	var unlockErr error
	return func() error {
		once.Do(func() {
			uErr := unlockFile(f)
			cErr := f.Close()
			if uErr != nil {
				unlockErr = fmt.Errorf("unlock %q: %w", lockPath, uErr)
			} else if cErr != nil {
				unlockErr = fmt.Errorf("close lock file %q: %w", lockPath, cErr)
			}
		})
		return unlockErr
	}, nil
}

// OpenRoot resolves any symlinks on dir before opening an *os.Root scoped to it.
func OpenRoot(dir string) (*os.Root, error) {
	if dir == "" {
		return nil, errors.New("open root: dir is empty")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve symlinks for %q: %w", dir, err)
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return nil, fmt.Errorf("open root %q: %w", resolved, err)
	}
	return root, nil
}

// AtomicWriteInRoot writes data to relPath inside rootDir using a kernel-enforced
// *os.Root. It rejects empty paths, null bytes, absolute or backslash paths, and
// ".." components, creates rootDir and any parent subdirectories inside the root,
// writes to a unique temporary file, syncs it, and atomically renames it into place.
func AtomicWriteInRoot(rootDir, relPath string, data []byte, perm os.FileMode) error {
	if strings.TrimSpace(rootDir) == "" || strings.TrimSpace(relPath) == "" {
		return errors.New("atomic write in root: root dir and relative path must be non-empty")
	}
	if strings.ContainsRune(rootDir, '\x00') || strings.ContainsRune(relPath, '\x00') {
		return errors.New("atomic write in root: path contains null byte")
	}
	if strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, `\`) || strings.ContainsRune(relPath, '\\') {
		return fmt.Errorf("atomic write in root: invalid relative path %q", relPath)
	}
	for _, seg := range strings.Split(relPath, "/") {
		if seg == ".." {
			return fmt.Errorf("atomic write in root: path %q contains '..' component", relPath)
		}
	}
	rel := path.Clean(strings.TrimPrefix(relPath, "./"))
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
		return fmt.Errorf("atomic write in root: invalid relative path %q", relPath)
	}
	if perm == 0 {
		perm = 0o600
	}

	if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return fmt.Errorf("atomic write in root: create root %q: %w", rootDir, err)
	}
	r, err := OpenRoot(rootDir)
	if err != nil {
		return fmt.Errorf("atomic write in root: %w", err)
	}
	defer func() { _ = r.Close() }()

	dir := path.Dir(rel)
	if dir != "." && dir != "" {
		if err := r.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("atomic write in root: mkdir %q: %w", dir, err)
		}
	}

	if fi, err := r.Lstat(rel); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("atomic write in root: target %q is a symlink", relPath)
	}

	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return fmt.Errorf("atomic write in root: generate temp suffix: %w", err)
	}
	tmpRel := path.Join(dir, "."+path.Base(rel)+"."+hex.EncodeToString(rnd[:])+".tmp")

	tmp, err := r.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return fmt.Errorf("atomic write in root: create temp %q: %w", tmpRel, err)
	}
	cleanup := func() {
		_ = tmp.Close()
		_ = r.Remove(tmpRel)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("atomic write in root: write temp %q: %w", tmpRel, err)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return fmt.Errorf("atomic write in root: chmod temp %q: %w", tmpRel, err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("atomic write in root: sync temp %q: %w", tmpRel, err)
	}
	if err := tmp.Close(); err != nil {
		_ = r.Remove(tmpRel)
		return fmt.Errorf("atomic write in root: close temp %q: %w", tmpRel, err)
	}
	if err := r.Rename(tmpRel, rel); err != nil {
		_ = r.Remove(tmpRel)
		return fmt.Errorf("atomic write in root: rename %q to %q: %w", tmpRel, rel, err)
	}
	return nil
}

// VerifyFileInRoot verifies via a kernel-enforced *os.Root that targetPath
// refers to an existing regular file strictly contained within rootDir.
func VerifyFileInRoot(rootDir, targetPath string) error {
	if strings.TrimSpace(rootDir) == "" || strings.TrimSpace(targetPath) == "" {
		return errors.New("verify file in root: root dir and target path must be non-empty")
	}
	if strings.ContainsRune(rootDir, '\x00') || strings.ContainsRune(targetPath, '\x00') {
		return errors.New("verify file in root: path contains null byte")
	}

	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return fmt.Errorf("verify file in root: resolve root %q: %w", rootDir, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return fmt.Errorf("verify file in root: resolve root symlinks %q: %w", rootDir, err)
	}
	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return fmt.Errorf("verify file in root: resolve target %q: %w", targetPath, err)
	}

	rel := containedRelPath(resolvedRoot, absTarget)
	if rel == "" && absRoot != resolvedRoot {
		rel = containedRelPath(absRoot, absTarget)
	}
	if rel == "" {
		if resolvedTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
			rel = containedRelPath(resolvedRoot, resolvedTarget)
		}
	}
	if rel == "" {
		return fmt.Errorf("verify file in root: %q escapes root %q", targetPath, rootDir)
	}

	r, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		return fmt.Errorf("verify file in root: open root %q: %w", resolvedRoot, err)
	}
	defer func() { _ = r.Close() }()

	info, err := r.Stat(filepath.ToSlash(rel))
	if err != nil {
		return fmt.Errorf("verify file in root: stat %q: %w", targetPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("verify file in root: %q is a directory", targetPath)
	}
	return nil
}

func containedRelPath(root, target string) string {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return ""
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return rel
}
