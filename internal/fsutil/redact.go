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

package fsutil

import "regexp"

var (
	pemBlockRe     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	urlKeyRedactRe = regexp.MustCompile(`(?i)([?&]key=)[^&\s'"#]+`)
	secretRedactRe = regexp.MustCompile(
		`(?i)(?:` +
			`AIza[0-9A-Za-z_-]{20,}|` +
			`sk-[0-9A-Za-z_-]{20,}|` +
			`ghp_[0-9A-Za-z]{20,}|` +
			`ya29\.[0-9A-Za-z._-]{20,}|` +
			`Bearer\s+[0-9A-Za-z._~+/-]+=*|` +
			`\b(?:GEMINI_API_KEY|GOOGLE_API_KEY|OPENAI_API_KEY|ANTHROPIC_API_KEY|AWS_SECRET_ACCESS_KEY|API_KEY|ACCESS_TOKEN|AUTHORIZATION|X-GOOG-API-KEY)\s*[=:]\s*(?:Bearer\s+)?['"]?[^\s'"]+['"]?|` +
			`\b(?:TOKEN|PASSWORD)\s*[=:]\s*['"]?[^\s'"]{8,}['"]?` +
			`)`,
	)
)

// RedactSecrets replaces API keys, bearer tokens, PEM private keys, URL query
// key parameters, and common KEY=value secret assignments with "[REDACTED]".
func RedactSecrets(s string) string {
	if s == "" {
		return ""
	}
	s = pemBlockRe.ReplaceAllString(s, "[REDACTED]")
	s = urlKeyRedactRe.ReplaceAllString(s, "${1}[REDACTED]")
	return secretRedactRe.ReplaceAllString(s, "[REDACTED]")
}
