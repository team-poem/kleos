// Package redact produces shareable copies of transcripts (spec 4-5). Three
// layers: secret patterns, sensitive-file tool results, home-path PII. Bump
// RulesVersion when a rule changes — sync refuses older versions.
package redact

import (
	"regexp"
	"strings"

	"github.com/team-poem/kleos/internal/transcript"
)

const RulesVersion = 1

type pattern struct {
	kind string
	re   *regexp.Regexp
}

var secretPatterns = []pattern{
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----(?s:.*?)-----END [A-Z ]*PRIVATE KEY-----`)},
	{"github-token", regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`)},
	{"github-token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`)},
	{"api-key", regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`)},
	{"aws-key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"slack-token", regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}\b`)},
	{"bearer-token", regexp.MustCompile(`\bBearer\s+[A-Za-z0-9._~+/-]{16,}\b`)},
}

// Keeps the key name, redacts only the assigned value.
var assignmentRe = regexp.MustCompile(`(?i)\b([\w-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key))(\s*[=:]\s*)('[^\s']{6,}'|"[^\s"]{6,}"|[^\s'"]{6,})`)

var credentialKeyRe = regexp.MustCompile(`(?i)(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key)$`)

var sensitivePathRe = regexp.MustCompile(`(?i)(^|/)\.env(\.[^/]*)?$|credentials|\.pem$|\.key$|id_rsa|id_ed25519`)

type Hits map[string]int

func (h Hits) Total() int {
	total := 0
	for _, n := range h {
		total += n
	}
	return total
}

func (h Hits) add(kind string, n int) {
	if n > 0 {
		h[kind] += n
	}
}

// String redacts one string value: secret patterns, credential assignments,
// then home-prefix masking.
func String(text, home string, hits Hits) string {
	out := text
	for _, p := range secretPatterns {
		n := 0
		out = p.re.ReplaceAllStringFunc(out, func(string) string {
			n++
			return "[REDACTED:" + p.kind + "]"
		})
		hits.add(p.kind, n)
	}
	n := 0
	out = assignmentRe.ReplaceAllStringFunc(out, func(match string) string {
		sub := assignmentRe.FindStringSubmatch(match)
		n++
		return sub[1] + sub[2] + "[REDACTED:credential]"
	})
	hits.add("credential", n)
	if home != "" {
		count := strings.Count(out, home)
		hits.add("home-path", count)
		out = strings.ReplaceAll(out, home, "~")
	}
	return out
}

func walk(value any, home string, hits Hits) any {
	switch v := value.(type) {
	case string:
		return String(v, home, hits)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = walk(item, home, hits)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			// Keys carry data too (path-keyed maps like trackedFileBackups).
			key := String(k, home, hits)
			// A credential-named key hides its value from string-level
			// patterns ({"token": "..."}), so the key itself is the evidence.
			if s, ok := item.(string); ok && len(s) >= 6 && credentialKeyRe.MatchString(k) {
				hits.add("credential", 1)
				out[key] = "[REDACTED:credential]"
				continue
			}
			out[key] = walk(item, home, hits)
		}
		return out
	default:
		return value
	}
}

func sensitiveToolUseIDs(events []transcript.Event) map[string]bool {
	ids := map[string]bool{}
	for _, e := range events {
		if e.Type() != "assistant" {
			continue
		}
		for _, block := range e.ContentBlocks() {
			if block["type"] != "tool_use" {
				continue
			}
			input, _ := block["input"].(map[string]any)
			path, _ := input["file_path"].(string)
			if path == "" {
				path, _ = input["notebook_path"].(string)
			}
			if path != "" && sensitivePathRe.MatchString(path) {
				if id, ok := block["id"].(string); ok {
					ids[id] = true
				}
			}
		}
	}
	return ids
}

// Events redacts a full transcript. Sensitive-file tool results are fully
// masked first — pattern rules can miss unknown secret formats, the source
// cannot.
func Events(events []transcript.Event, home string) ([]transcript.Event, Hits) {
	hits := Hits{}
	sensitive := sensitiveToolUseIDs(events)
	out := make([]transcript.Event, len(events))
	for i, e := range events {
		masked := maskSensitiveResults(e, sensitive, hits)
		out[i] = transcript.Event(walk(map[string]any(masked), home, hits).(map[string]any))
	}
	return out, hits
}

func maskSensitiveResults(e transcript.Event, sensitive map[string]bool, hits Hits) transcript.Event {
	if e.Type() != "user" || len(sensitive) == 0 {
		return e
	}
	m := e.Message()
	list, ok := m["content"].([]any)
	if !ok {
		return e
	}
	changed := false
	newList := make([]any, len(list))
	for i, item := range list {
		block, ok := item.(map[string]any)
		if !ok || block["type"] != "tool_result" {
			newList[i] = item
			continue
		}
		id, _ := block["tool_use_id"].(string)
		if !sensitive[id] {
			newList[i] = item
			continue
		}
		hits.add("sensitive-file", 1)
		newBlock := make(map[string]any, len(block))
		for k, v := range block {
			newBlock[k] = v
		}
		newBlock["content"] = "[REDACTED:sensitive-file]"
		newList[i] = newBlock
		changed = true
	}
	if !changed {
		return e
	}
	newMsg := make(map[string]any, len(m))
	for k, v := range m {
		newMsg[k] = v
	}
	newMsg["content"] = newList
	newEvent := make(transcript.Event, len(e))
	for k, v := range e {
		newEvent[k] = v
	}
	newEvent["message"] = newMsg
	return newEvent
}

// AuditEvents runs the detector patterns over decoded string values — the
// same domain the redactor operates on, so JSON escapes cannot masquerade as
// secrets.
func AuditEvents(events []transcript.Event) Hits {
	residual := Hits{}
	for _, e := range events {
		auditWalk(map[string]any(e), residual)
	}
	return residual
}

func auditWalk(value any, residual Hits) {
	switch v := value.(type) {
	case string:
		for _, p := range secretPatterns {
			residual.add(p.kind, len(p.re.FindAllString(v, -1)))
		}
		for _, m := range assignmentRe.FindAllString(v, -1) {
			if !strings.Contains(m, "[REDACTED") {
				residual.add("credential", 1)
			}
		}
	case []any:
		for _, item := range v {
			auditWalk(item, residual)
		}
	case map[string]any:
		for k, item := range v {
			auditWalk(k, residual)
			auditWalk(item, residual)
		}
	}
}
