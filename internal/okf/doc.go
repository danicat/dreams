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

package okf

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/danicat/dreams/internal/fsutil"
)

// ParseFrontmatter splits OKF YAML frontmatter from a Markdown document and
// unmarshals it into a typed CardMeta. If text does not start with a YAML
// frontmatter fence ("---\n"), it returns an empty CardMeta and the full text.
func ParseFrontmatter(text string) (CardMeta, string, error) {
	var meta CardMeta
	body, hasFM, err := ParseFrontmatterInto(text, &meta)
	if err != nil {
		return CardMeta{}, "", err
	}
	if !hasFM {
		return CardMeta{}, text, nil
	}
	return meta, body, nil
}

// ParseFrontmatterInto splits OKF YAML frontmatter and unmarshals it into out.
// It returns the remaining Markdown body and whether frontmatter was present.
func ParseFrontmatterInto(text string, out any) (string, bool, error) {
	norm := text
	if strings.ContainsRune(text, '\r') {
		norm = strings.ReplaceAll(text, "\r\n", "\n")
	}
	if !strings.HasPrefix(norm, "---\n") {
		return text, false, nil
	}

	rest := norm[4:]
	var fmText, body string
	if idx := strings.Index(rest, "\n---\n"); idx != -1 {
		fmText = rest[:idx]
		body = strings.TrimLeft(rest[idx+5:], "\n")
	} else if strings.HasSuffix(rest, "\n---") {
		fmText = rest[:len(rest)-4]
		body = ""
	} else if rest == "---" || strings.HasPrefix(rest, "---\n") {
		fmText = ""
		body = strings.TrimLeft(strings.TrimPrefix(rest, "---"), "\n")
	} else {
		return text, false, nil
	}

	if strings.TrimSpace(fmText) != "" {
		if err := yaml.Unmarshal([]byte(fmText), out); err != nil {
			return "", true, fmt.Errorf("unmarshal yaml frontmatter: %w", err)
		}
	}
	return body, true, nil
}

// MarshalDoc serializes CardMeta as YAML frontmatter followed by the Markdown body.
func MarshalDoc(meta CardMeta, body string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(meta); err != nil {
		_ = enc.Close()
		return nil, fmt.Errorf("marshal frontmatter: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("close yaml encoder: %w", err)
	}
	if !bytes.HasSuffix(buf.Bytes(), []byte("\n")) {
		buf.WriteByte('\n')
	}
	buf.WriteString("---\n")
	trimmed := strings.TrimSpace(body)
	if trimmed != "" {
		buf.WriteByte('\n')
		buf.WriteString(trimmed)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// ReadDoc reads an OKF Markdown card from path and parses its frontmatter and body.
func ReadDoc(path string) (CardMeta, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CardMeta{}, "", fmt.Errorf("read doc %q: %w", path, err)
	}
	meta, body, err := ParseFrontmatter(string(data))
	if err != nil {
		return CardMeta{}, "", fmt.Errorf("parse doc %q: %w", path, err)
	}
	return meta, body, nil
}

// WriteDoc marshals meta and body as an OKF Markdown card and writes it
// atomically with mode 0600 at relPath strictly inside allowedRoot.
func WriteDoc(allowedRoot, relPath string, meta CardMeta, body string) error {
	data, err := MarshalDoc(meta, body)
	if err != nil {
		return fmt.Errorf("marshal doc %q: %w", relPath, err)
	}
	if err := fsutil.AtomicWriteInRoot(allowedRoot, relPath, data, 0o600); err != nil {
		return fmt.Errorf("write doc %q: %w", relPath, err)
	}
	return nil
}
