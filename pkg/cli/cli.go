// Package cli is the single entry point with side effects: argv parsing,
// stdout, exit codes. Everything else lives in focused packages.
package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/team-poem/kleos/pkg/archive"
	"github.com/team-poem/kleos/pkg/gitx"
	"github.com/team-poem/kleos/pkg/prlink"
	"github.com/team-poem/kleos/pkg/redact"
	"github.com/team-poem/kleos/pkg/syncer"
	"github.com/team-poem/kleos/pkg/timeline"
	"github.com/team-poem/kleos/pkg/transcript"
	"github.com/team-poem/kleos/pkg/viewer"
	"github.com/team-poem/kleos/pkg/watcher"
)

const version = "0.2.0"

const help = `kleos — agent session provenance. Deeds vanish; the record endures.

Usage:
  kleos init [--store <url>] [--viewer <url>]
                              create the local archive; set team store and viewer url;
                              install the git hook
  kleos index [--all]         index Claude Code transcripts (--all: full rescan)
  kleos show <session|sha|pr> [--timeline] [--tools]
                              show sessions; --timeline renders the conversation
  kleos watch                 resident mode: auto index+redact+sync on changes
  kleos serve [--port <n>] [--store [url]]
                              web viewer (list, timeline, /c/<sha> links);
                              --store serves the team store instead of the local archive
  kleos redact [--audit]      create shareable redacted copies; --audit checks residue
  kleos sync [--dry-run]      upload redacted+manifest to the team store (fail-closed)
  kleos pr-comment <pr> [--post] [--viewer <url>]
                              render the PR comment with deep links to the sessions
                              behind it; --post publishes it with the gh cli
  kleos help                  show this help

Team store urls:
  file:///path/to/store
  s3://<bucket>[/<prefix>][?region=&endpoint=&pathStyle=]
    credentials come from AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY or
    ~/.aws/credentials (AWS_PROFILE); endpoint= points at MinIO, R2, Ceph…
`

func Execute(args []string) error {
	command := ""
	if len(args) > 0 {
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "", "help", "--help":
		fmt.Print(help)
		return nil
	case "--version":
		fmt.Println(version)
		return nil
	case "init":
		return runInit(args)
	case "index":
		return runIndex(args)
	case "show":
		return runShow(args)
	case "redact":
		return runRedact(args)
	case "sync":
		return runSync(args)
	case "serve":
		return runServe(args)
	case "watch":
		return runWatch()
	case "pr-comment":
		return runPRComment(args)
	default:
		return fmt.Errorf("unknown command %q — try `kleos help`", command)
	}
}

func runInit(args []string) error {
	root := archive.DefaultRoot()
	if err := os.MkdirAll(filepath.Join(root, "sessions"), 0o755); err != nil {
		return err
	}
	fmt.Println("archive ready at " + root)
	if i := slices.Index(args, "--store"); i != -1 && i+1 < len(args) {
		storeURL := args[i+1]
		if _, err := syncer.NewStore(storeURL); err != nil {
			return err
		}
		cfg := syncer.LoadConfig()
		cfg.Store = storeURL
		if err := syncer.SaveConfig(cfg); err != nil {
			return err
		}
		fmt.Println("team store set: " + storeURL)
	}
	if i := slices.Index(args, "--viewer"); i != -1 && i+1 < len(args) {
		cfg := syncer.LoadConfig()
		cfg.Viewer = strings.TrimSuffix(args[i+1], "/")
		if err := syncer.SaveConfig(cfg); err != nil {
			return err
		}
		fmt.Println("viewer url set: " + cfg.Viewer)
	}
	cwd, err := os.Getwd()
	if err == nil {
		switch gitx.InstallHook(cwd) {
		case gitx.HookInstalled:
			fmt.Println("git hook installed: prepare-commit-msg (Agent-Session trailer)")
		case gitx.HookForeign:
			fmt.Println("skipped git hook: a prepare-commit-msg hook from another tool exists")
		}
	}
	return nil
}

func runIndex(args []string) error {
	start := time.Now()
	_, stats, err := archive.IndexTranscripts(archive.IndexOptions{All: slices.Contains(args, "--all")})
	if err != nil {
		return err
	}
	fmt.Printf("scanned %d transcripts in %.1fs — indexed %d, skipped %d, commits %d confirmed + %d inferred, bad lines %d, errors %d\n",
		stats.Scanned, time.Since(start).Seconds(), stats.Indexed, stats.Skipped, stats.Commits, stats.Inferred, stats.BadLines, stats.Errors)
	fmt.Println("archive: " + archive.DefaultRoot())
	return nil
}

func runShow(args []string) error {
	query := positionalArg(args)
	if query == "" {
		return fmt.Errorf("usage: kleos show <session-id|commit-sha|pr-number> [--timeline] [--tools]")
	}
	root := archive.DefaultRoot()
	idx, err := archive.LoadIndex(root)
	if err != nil {
		return fmt.Errorf("no index yet — run `kleos index` first")
	}
	found := idx.Find(query)
	if found.Kind == "none" {
		return fmt.Errorf("nothing matches %q", query)
	}
	if found.Kind == "pr" {
		fmt.Println("pull request " + strings.Join(found.PRs, ", ") + " was produced by:")
	}
	if found.Kind == "commit" {
		labels := make([]string, len(found.Shas))
		for i, sha := range found.Shas {
			entry := idx.Commits[sha]
			grade := "inferred"
			if entry.Confirmed {
				grade = "confirmed"
			}
			labels[i] = fmt.Sprintf("%s (%s) [%s]", shorten(sha, 12), entry.Repo, grade)
		}
		fmt.Println("commit " + strings.Join(labels, ", ") + " was produced by:")
	}
	for _, id := range found.SessionIDs {
		printSessionRow(id, idx.Sessions[id])
	}
	if slices.Contains(args, "--timeline") {
		if len(found.SessionIDs) != 1 {
			return fmt.Errorf("--timeline needs exactly one matching session")
		}
		return printTimeline(root, found.SessionIDs[0], slices.Contains(args, "--tools"))
	}
	return nil
}

func printSessionRow(id string, row archive.SessionRow) {
	title := row.Title
	if title == "" {
		title = "(untitled)"
	}
	fmt.Printf("  %s\n", id)
	fmt.Printf("    title:    %s\n", title)
	fmt.Printf("    repo:     %s  branches: %s\n", orDash(row.Repo), orDash(strings.Join(row.Branches, ", ")))
	fmt.Printf("    commits:  %d confirmed + %d inferred  prs: %d  prompts: %d\n",
		row.Commits, row.InferredCommits, row.PRs, row.HumanPrompts)
	fmt.Printf("    time:     %s → %s\n", row.TimeRange[0], row.TimeRange[1])
}

func printTimeline(root, sessionID string, includeTools bool) error {
	m, err := archive.LoadManifest(root, sessionID)
	if err != nil {
		return fmt.Errorf("no manifest for %s — run `kleos index` first", sessionID)
	}
	if m.Source.Path == "" {
		return fmt.Errorf("original transcript is not available on this machine")
	}
	events, _, err := transcript.Read(m.Source.Path)
	if err != nil {
		return fmt.Errorf("original transcript is not available on this machine")
	}
	marks := map[string]string{"human": "●", "assistant": "○", "tool": "·", "commit": "✓"}
	fmt.Println()
	for _, e := range timeline.Build(events, includeTools) {
		hhmm := "--:--"
		if len(e.Time) >= 16 {
			hhmm = e.Time[11:16]
		}
		fmt.Printf("  %s [%s] %s: %s\n", marks[e.Kind], hhmm, e.Label, oneLine(e.Text, 110))
	}
	return nil
}

func runRedact(args []string) error {
	root := archive.DefaultRoot()
	home, _ := os.UserHomeDir()
	if slices.Contains(args, "--audit") {
		report, err := redact.Audit(root)
		if err != nil {
			return err
		}
		fmt.Printf("audited %d redacted sessions\n", report.Sessions)
		if len(report.Unredacted) > 0 {
			fmt.Printf("unredacted sessions: %d (run `kleos redact`)\n", len(report.Unredacted))
		}
		if len(report.StaleRules) > 0 {
			fmt.Printf("stale rules: %d sessions redacted by an older rules version\n", len(report.StaleRules))
		}
		if len(report.ResidualBySession) > 0 {
			for id, residual := range report.ResidualBySession {
				fmt.Fprintf(os.Stderr, "  %s: %v\n", id, residual)
			}
			return fmt.Errorf("RESIDUAL SECRETS in %d session(s)", len(report.ResidualBySession))
		}
		fmt.Println("residual secrets: 0 (known patterns)")
		return nil
	}
	stats, err := redact.Run(root, home, nil)
	if err != nil {
		return err
	}
	fmt.Printf("redacted %d sessions (skipped %d without source)\n", stats.Sessions, stats.SkippedNoSource)
	fmt.Printf("hits — %v\n", stats.Hits)
	return nil
}

func runSync(args []string) error {
	cfg := syncer.LoadConfig()
	if cfg.Store == "" {
		return fmt.Errorf("no team store configured — run `kleos init --store file:///path/to/store` or `--store s3://<bucket>/<prefix>`")
	}
	store, err := syncer.NewStore(cfg.Store)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	stats, err := syncer.Run(store, archive.DefaultRoot(), home, slices.Contains(args, "--dry-run"))
	if err != nil {
		return err
	}
	verb := "uploaded"
	if stats.DryRun {
		verb = "would upload"
	}
	fmt.Printf("%s %d sessions to %s\n", verb, stats.Uploaded, cfg.Store)
	byReason := map[string]int{}
	for _, s := range stats.Skipped {
		byReason[s.Reason]++
	}
	for reason, n := range byReason {
		fmt.Printf("skipped %d: %s\n", n, reason)
	}
	return nil
}

const defaultViewerURL = "http://127.0.0.1:4747"

// runPRComment renders the comment that carries the record to people who
// never installed kleos. It prints by default: publishing into someone
// else's pull request happens only when asked with --post.
func runPRComment(args []string) error {
	ref, ok := prlink.ParseRef(positionalArg(args, "--viewer"))
	if !ok {
		return fmt.Errorf("usage: kleos pr-comment <pr-url|org/repo#12|12> [--post] [--viewer <url>]")
	}
	idx, err := archive.LoadIndex(archive.DefaultRoot())
	if err != nil {
		return fmt.Errorf("no index yet — run `kleos index` first")
	}
	found := idx.FindPR(ref)
	if found.Kind != "pr" {
		return fmt.Errorf("no indexed session links to %s — is the PR in the session's pr-link evidence?", ref.Key())
	}
	// The index key carries the repo the evidence actually named, which a
	// bare number on the command line does not.
	if resolved, ok := prlink.ParseRef(strings.Replace(found.PRs[0], "#", "/pull/", 1)); ok {
		ref = resolved
	}

	viewerURL := firstNonEmpty(flagValue(args, "--viewer"), syncer.LoadConfig().Viewer, defaultViewerURL)
	sessions := make([]prlink.Session, 0, len(found.SessionIDs))
	for _, id := range found.SessionIDs {
		row := idx.Sessions[id]
		var shas []string
		for sha, entry := range idx.Commits {
			if entry.Confirmed && slices.Contains(entry.Sessions, id) {
				shas = append(shas, sha)
			}
		}
		sort.Strings(shas)
		sessions = append(sessions, prlink.Session{
			ID: id, Title: row.Title, Prompts: row.HumanPrompts,
			Commits: shas, Date: shorten(row.TimeRange[0], 10), Inferred: row.InferredCommits,
		})
	}
	body := prlink.Comment(viewerURL, ref, sessions)
	fmt.Print(body)
	if !slices.Contains(args, "--post") {
		fmt.Fprintln(os.Stderr, "\n(not posted — add --post to publish it with `gh`)")
		return nil
	}
	return postComment(ref, body)
}

// postComment shells out to the gh cli, the same way gitx shells out to git:
// no vendored GitHub client, and the user's existing auth is reused.
func postComment(ref prlink.Ref, body string) error {
	if ref.Repo == "" {
		return fmt.Errorf("--post needs to know the repo — pass the pull request url or org/repo#%s", ref.Number)
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return fmt.Errorf("gh cli not found — copy the comment above, or install gh to use --post")
	}
	cmd := exec.Command("gh", "pr", "comment", ref.Number, "--repo", ref.Slug(), "--body-file", "-")
	cmd.Stdin = strings.NewReader(body)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh pr comment failed: %w", err)
	}
	fmt.Println("posted to " + ref.Slug() + "#" + ref.Number)
	return nil
}

// positionalArg returns the first argument that is not a flag or a flag's
// value. valueFlags names the flags that consume the argument after them, so
// `pr-comment --viewer https://k 159` still reads 159 as the pull request.
func positionalArg(args []string, valueFlags ...string) string {
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "--") {
			return args[i]
		}
		if slices.Contains(valueFlags, args[i]) {
			i++
		}
	}
	return ""
}

func flagValue(args []string, name string) string {
	if i := slices.Index(args, name); i != -1 && i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
		return args[i+1]
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func runServe(args []string) error {
	port := "4747"
	if i := slices.Index(args, "--port"); i != -1 && i+1 < len(args) {
		port = args[i+1]
	}
	source, err := serveSource(args)
	if err != nil {
		return err
	}
	server := &viewer.Server{Source: source}
	fmt.Println("kleos viewer at http://127.0.0.1:" + port + " — serving " + source.Label())
	fmt.Println("deep links: /s/<session>  /c/<commit-sha>")
	return http.ListenAndServe("127.0.0.1:"+port, server.Handler()) //nolint:gosec // local-only viewer
}

// serveSource picks the archive to render: the local one by default, or a
// team store with `--store` (bare: the configured store; with a url: that
// one). Serving a store is how a teammate opens someone else's session.
func serveSource(args []string) (viewer.Source, error) {
	i := slices.Index(args, "--store")
	if i == -1 {
		return viewer.Local(archive.DefaultRoot()), nil
	}
	storeURL := ""
	if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
		storeURL = args[i+1]
	} else {
		storeURL = syncer.LoadConfig().Store
	}
	if storeURL == "" {
		return nil, fmt.Errorf("no team store configured — pass `kleos serve --store <url>` or set one with `kleos init --store <url>`")
	}
	store, err := syncer.NewStore(storeURL)
	if err != nil {
		return nil, err
	}
	return viewer.FromStore(store, storeURL), nil
}

func runWatch() error {
	fmt.Println("kleos watch — indexing new sessions as they change (ctrl-c to stop)")
	log := func(line string) {
		fmt.Printf("[%s] %s\n", time.Now().Format("15:04:05"), line)
	}
	opts := watcher.Options{StoreURL: syncer.LoadConfig().Store, Log: log}
	result, err := watcher.RunCycle(opts)
	if err != nil {
		return err
	}
	log(fmt.Sprintf("cycle: indexed %d, redacted %d, uploaded %d", result.Indexed, result.Redacted, result.Uploaded))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	watcher.Watch(ctx, opts)
	return nil
}

func shorten(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func oneLine(text string, max int) string {
	flat := strings.Join(strings.Fields(strings.ReplaceAll(text, "\n", " ⏎ ")), " ")
	runes := []rune(flat)
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return flat
}
