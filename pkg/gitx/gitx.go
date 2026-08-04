// Package gitx shells out to git for evidence gathering. Every function is
// best-effort: a missing directory, repo, or remote yields zero values, never
// an error — inferred links degrade gracefully by design.
package gitx

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	sshRemoteRe  = regexp.MustCompile(`^git@([^:]+):(.+?)(?:\.git)?/?$`)
	httpRemoteRe = regexp.MustCompile(`^(?:https?|ssh|git)://(?:[^@/]+@)?([^/:]+)(?::\d+)?/(.+?)(?:\.git)?/?$`)
)

// NormalizeRemote maps "git@github.com:org/repo.git" and
// "https://github.com/org/repo.git" to "github.com/org/repo".
func NormalizeRemote(url string) string {
	if m := sshRemoteRe.FindStringSubmatch(url); m != nil {
		return m[1] + "/" + m[2]
	}
	if m := httpRemoteRe.FindStringSubmatch(url); m != nil {
		return m[1] + "/" + m[2]
	}
	return ""
}

var (
	remoteMu    sync.Mutex
	remoteCache = map[string]string{}
)

func run(dir string, timeout time.Duration, args ...string) (string, bool) {
	if dir == "" {
		return "", false
	}
	if _, err := os.Stat(dir); err != nil {
		return "", false
	}
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() {
		out, err = cmd.Output()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		return "", false
	}
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// CanonicalRepoID resolves a session cwd to its canonical repo id, cached per
// process.
func CanonicalRepoID(cwd string) string {
	if cwd == "" {
		return ""
	}
	remoteMu.Lock()
	if id, ok := remoteCache[cwd]; ok {
		remoteMu.Unlock()
		return id
	}
	remoteMu.Unlock()

	id := ""
	if url, ok := run(cwd, 3*time.Second, "remote", "get-url", "origin"); ok {
		id = NormalizeRemote(url)
	}
	remoteMu.Lock()
	remoteCache[cwd] = id
	remoteMu.Unlock()
	return id
}

// UserCommit is an E2/E3 candidate: a commit by the local git user inside a
// time window, with any Agent-Session trailers it carries.
type UserCommit struct {
	Sha             string
	TrailerSessions []string
}

// ListUserCommits returns commits authored by the repo's configured user
// between since and until (ISO timestamps).
func ListUserCommits(cwd, since, until string) []UserCommit {
	if cwd == "" || since == "" || until == "" {
		return nil
	}
	email, ok := run(cwd, 3*time.Second, "config", "user.email")
	if !ok || email == "" {
		return nil
	}
	out, ok := run(cwd, 10*time.Second, "log", "--all",
		"--since="+since, "--until="+until, "--author="+email,
		"--pretty=%H\x1f%(trailers:key=Agent-Session,valueonly,separator=\x1e)")
	if !ok {
		return nil
	}
	var commits []UserCommit
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		sha, trailers, _ := strings.Cut(line, "\x1f")
		c := UserCommit{Sha: sha}
		for t := range strings.SplitSeq(trailers, "\x1e") {
			if t = strings.TrimSpace(t); t != "" {
				c.TrailerSessions = append(c.TrailerSessions, t)
			}
		}
		commits = append(commits, c)
	}
	return commits
}
