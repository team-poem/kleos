// Package join implements the spec §5 evidence merge: E1 bash-output and E3
// trailers confirm a link, E2 time-window alone infers one.
package join

import (
	"slices"
	"strings"

	"github.com/team-poem/kleos/internal/gitx"
	"github.com/team-poem/kleos/internal/manifest"
)

func IsConfirmed(c manifest.Commit) bool {
	return slices.Contains(c.Evidence, "bash-output") || slices.Contains(c.Evidence, "trailer")
}

// GradeCandidate decides how a time-window candidate joins a session: its own
// trailer confirms, a foreign trailer excludes (nil), no trailer infers.
func GradeCandidate(sessionID string, c gitx.UserCommit) []string {
	if slices.Contains(c.TrailerSessions, sessionID) {
		return []string{"trailer", "time-window"}
	}
	if len(c.TrailerSessions) > 0 {
		return nil
	}
	return []string{"time-window"}
}

// MergeCandidates folds graded candidates into E1 commits: a sha-prefix match
// only adds evidence (and upgrades to the full sha), the rest join as new
// commits.
func MergeCandidates(commits []manifest.Commit, sessionID, repo string, candidates []gitx.UserCommit) []manifest.Commit {
	merged := make([]manifest.Commit, len(commits))
	copy(merged, commits)
	for _, cand := range candidates {
		evidence := GradeCandidate(sessionID, cand)
		if evidence == nil {
			continue
		}
		matched := false
		for i := range merged {
			if strings.HasPrefix(cand.Sha, merged[i].Sha) || strings.HasPrefix(merged[i].Sha, cand.Sha) {
				for _, ev := range evidence {
					if !slices.Contains(merged[i].Evidence, ev) {
						merged[i].Evidence = append(merged[i].Evidence, ev)
					}
				}
				if len(cand.Sha) > len(merged[i].Sha) {
					merged[i].Sha = cand.Sha
				}
				matched = true
				break
			}
		}
		if !matched {
			merged = append(merged, manifest.Commit{Sha: cand.Sha, Evidence: evidence, Repo: repo})
		}
	}
	return merged
}
