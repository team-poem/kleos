package redact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/team-poem/kleos/internal/archive"
	"github.com/team-poem/kleos/internal/transcript"
)

type RunStats struct {
	Sessions        int
	SkippedNoSource int
	Hits            Hits
}

// Run redacts sessions in the archive (all, or Only these ids), writing
// redacted.jsonl and stamping manifest.redaction.
func Run(root, home string, only map[string]bool) (RunStats, error) {
	stats := RunStats{Hits: Hits{}}
	sessionsRoot := filepath.Join(root, "sessions")
	entries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return stats, err
	}
	for _, entry := range entries {
		id := entry.Name()
		if only != nil && !only[id] {
			continue
		}
		m, err := archive.LoadManifest(root, id)
		if err != nil {
			continue
		}
		if m.Source.Path == "" {
			stats.SkippedNoSource++
			continue
		}
		events, _, err := transcript.Read(m.Source.Path)
		if err != nil {
			stats.SkippedNoSource++
			continue
		}
		redacted, hits := Events(events, home)

		var sb strings.Builder
		for _, e := range redacted {
			line, err := json.Marshal(e)
			if err != nil {
				continue
			}
			sb.Write(line)
			sb.WriteByte('\n')
		}
		dir := archive.SessionDir(root, id)
		if err := os.WriteFile(filepath.Join(dir, "redacted.jsonl"), []byte(sb.String()), 0o644); err != nil {
			return stats, err
		}

		version := RulesVersion
		m.Redaction.Applied = true
		m.Redaction.RulesVersion = &version
		m.Redaction.Hits = hits.Total()
		data, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return stats, err
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), append(data, '\n'), 0o644); err != nil {
			return stats, err
		}

		for kind, n := range hits {
			stats.Hits[kind] += n
		}
		stats.Sessions++
	}
	return stats, nil
}

type AuditReport struct {
	Sessions          int
	Unredacted        []string
	StaleRules        []string
	ResidualBySession map[string]Hits
}

// Audit verifies every redacted copy: detector patterns must find nothing.
func Audit(root string) (AuditReport, error) {
	report := AuditReport{ResidualBySession: map[string]Hits{}}
	sessionsRoot := filepath.Join(root, "sessions")
	entries, err := os.ReadDir(sessionsRoot)
	if err != nil {
		return report, err
	}
	for _, entry := range entries {
		id := entry.Name()
		m, err := archive.LoadManifest(root, id)
		if err != nil {
			continue
		}
		redactedPath := filepath.Join(archive.SessionDir(root, id), "redacted.jsonl")
		if _, err := os.Stat(redactedPath); err != nil || !m.Redaction.Applied {
			report.Unredacted = append(report.Unredacted, id)
			continue
		}
		if m.Redaction.RulesVersion == nil || *m.Redaction.RulesVersion != RulesVersion {
			report.StaleRules = append(report.StaleRules, id)
		}
		events, _, err := transcript.Read(redactedPath)
		if err != nil {
			report.Unredacted = append(report.Unredacted, id)
			continue
		}
		if residual := AuditEvents(events); len(residual) > 0 {
			report.ResidualBySession[id] = residual
		}
		report.Sessions++
	}
	sort.Strings(report.Unredacted)
	sort.Strings(report.StaleRules)
	return report, nil
}
