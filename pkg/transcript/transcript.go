// Package transcript reads Claude Code JSONL transcripts tolerantly: the
// format is undocumented and internal, so unknown types and fields pass
// through and malformed lines are counted, never fatal.
package transcript

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// Event is one transcript line. It stays schemaless on purpose — the format
// is not ours to pin down.
type Event map[string]any

func (e Event) Str(key string) string {
	s, _ := e[key].(string)
	return s
}

func (e Event) Bool(key string) bool {
	b, _ := e[key].(bool)
	return b
}

func (e Event) Type() string      { return e.Str("type") }
func (e Event) Timestamp() string { return e.Str("timestamp") }

func (e Event) Message() map[string]any {
	m, _ := e["message"].(map[string]any)
	return m
}

// ContentBlocks returns message.content when it is a block array; a plain
// string content yields nil.
func (e Event) ContentBlocks() []map[string]any {
	m := e.Message()
	if m == nil {
		return nil
	}
	list, _ := m["content"].([]any)
	blocks := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if b, ok := item.(map[string]any); ok {
			blocks = append(blocks, b)
		}
	}
	return blocks
}

// ContentString returns message.content when it is a plain string (a human
// prompt), else "".
func (e Event) ContentString() string {
	m := e.Message()
	if m == nil {
		return ""
	}
	s, _ := m["content"].(string)
	return s
}

// IsHumanPrompt applies the spec 4-4 human test: user event, string content,
// not a sidechain, not meta.
func (e Event) IsHumanPrompt() bool {
	return e.Type() == "user" && e.ContentString() != "" && !e.Bool("isSidechain") && !e.Bool("isMeta")
}

// Read parses a transcript file. Bad lines are counted, not returned as
// errors.
func Read(path string) (events []Event, badLines int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return ReadFrom(f)
}

// ReadFrom parses transcript JSONL from any reader — a local file, or a
// redacted copy fetched from the team store. Lines can be many megabytes
// (embedded images), hence ReadString over a large buffer.
func ReadFrom(reader io.Reader) (events []Event, badLines int, err error) {
	r := bufio.NewReaderSize(reader, 1<<20)
	for {
		line, readErr := r.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			var e Event
			if json.Unmarshal([]byte(trimmed), &e) == nil {
				events = append(events, e)
			} else {
				badLines++
			}
		}
		if readErr == io.EOF {
			return events, badLines, nil
		}
		if readErr != nil {
			return events, badLines, readErr
		}
	}
}

// ToolResultText flattens a tool_result block's content, which is either a
// string or a list of text blocks.
func ToolResultText(content any) string {
	switch v := content.(type) {
	case string:
		return v
	case []any:
		var sb strings.Builder
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					sb.WriteString(s)
					sb.WriteString("\n")
				}
			}
		}
		return sb.String()
	}
	return ""
}
