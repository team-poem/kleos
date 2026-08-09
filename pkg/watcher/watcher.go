// Package watcher runs the resident pipeline (spec 6-1): detect transcript
// changes, then index -> redact changed sessions -> fail-closed sync. It
// polls mtimes with the standard library instead of taking an fsnotify
// dependency; scanning ~100 files every few seconds is negligible.
package watcher

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/team-poem/kleos/pkg/archive"
	"github.com/team-poem/kleos/pkg/redact"
	"github.com/team-poem/kleos/pkg/syncer"
)

type CycleResult struct {
	Indexed  int
	Redacted int
	Uploaded int
}

type Options struct {
	Root            string
	TranscriptsRoot string
	StoreURL        string
	Interval        time.Duration
	Log             func(string)
}

func (o *Options) fill() {
	if o.Root == "" {
		o.Root = archive.DefaultRoot()
	}
	if o.TranscriptsRoot == "" {
		o.TranscriptsRoot = archive.DefaultTranscriptsRoot()
	}
	if o.Interval <= 0 {
		o.Interval = 3 * time.Second
	}
	if o.Log == nil {
		o.Log = func(string) {}
	}
}

// RunCycle performs one pipeline pass.
func RunCycle(opts Options) (CycleResult, error) {
	opts.fill()
	if err := archive.CheckIndexWriterCompatibility(opts.Root); err != nil {
		return CycleResult{}, err
	}
	_, stats, err := archive.IndexTranscripts(archive.IndexOptions{
		Root:            opts.Root,
		TranscriptsRoot: opts.TranscriptsRoot,
	})
	if err != nil {
		return CycleResult{}, err
	}
	result := CycleResult{Indexed: stats.Indexed}
	if stats.Indexed == 0 {
		return result, nil
	}
	only := map[string]bool{}
	for _, id := range stats.IndexedIDs {
		only[id] = true
	}
	home, _ := os.UserHomeDir()
	redactStats, err := redact.Run(opts.Root, home, only)
	if err != nil {
		return result, err
	}
	result.Redacted = redactStats.Sessions
	if opts.StoreURL != "" {
		store, err := syncer.NewStore(opts.StoreURL)
		if err != nil {
			return result, err
		}
		syncStats, err := syncer.Run(store, opts.Root, home, false)
		if err != nil {
			return result, err
		}
		result.Uploaded = syncStats.Uploaded
	}
	return result, nil
}

func fingerprint(transcriptsRoot string) map[string]int64 {
	fp := map[string]int64{}
	for _, file := range archive.ListTranscriptFiles(transcriptsRoot) {
		if info, err := os.Stat(file); err == nil {
			fp[file] = info.ModTime().UnixMilli()
		}
	}
	return fp
}

func changed(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return true
	}
	for k, v := range a {
		if b[k] != v {
			return true
		}
	}
	return false
}

// Watch polls for transcript changes until ctx is done. A failing cycle logs
// and keeps the daemon alive.
func Watch(ctx context.Context, opts Options) {
	opts.fill()
	last := map[string]int64{}
	lastCompatibilityError := ""
	ticker := time.NewTicker(opts.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := archive.CheckIndexWriterCompatibility(opts.Root); err != nil {
			if err.Error() != lastCompatibilityError {
				opts.Log("cycle failed: " + err.Error())
				lastCompatibilityError = err.Error()
			}
			continue
		}
		lastCompatibilityError = ""
		current := fingerprint(opts.TranscriptsRoot)
		if !changed(current, last) {
			continue
		}
		last = current
		result, err := RunCycle(opts)
		if err != nil {
			opts.Log("cycle failed: " + err.Error())
			continue
		}
		opts.Log(fmt.Sprintf("cycle: indexed %d, redacted %d, uploaded %d", result.Indexed, result.Redacted, result.Uploaded))
	}
}
