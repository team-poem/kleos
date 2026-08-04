package join

import (
	"reflect"
	"testing"

	"github.com/team-poem/kleos/internal/gitx"
	"github.com/team-poem/kleos/internal/manifest"
)

func TestGradeCandidate(t *testing.T) {
	own := gitx.UserCommit{Sha: "a", TrailerSessions: []string{"s1"}}
	foreign := gitx.UserCommit{Sha: "a", TrailerSessions: []string{"s2"}}
	none := gitx.UserCommit{Sha: "a"}

	if got := GradeCandidate("s1", own); !reflect.DeepEqual(got, []string{"trailer", "time-window"}) {
		t.Errorf("own trailer = %v", got)
	}
	if got := GradeCandidate("s1", foreign); got != nil {
		t.Errorf("foreign trailer should drop, got %v", got)
	}
	if got := GradeCandidate("s1", none); !reflect.DeepEqual(got, []string{"time-window"}) {
		t.Errorf("no trailer = %v", got)
	}
}

func TestMergeCandidates(t *testing.T) {
	commits := []manifest.Commit{{Sha: "abc1234", Evidence: []string{"bash-output"}, Repo: "g/t/r"}}
	full := "abc1234000000000000000000000000000000000"
	merged := MergeCandidates(commits, "s1", "g/t/r", []gitx.UserCommit{
		{Sha: full},      // prefix-matches: adds evidence, upgrades sha
		{Sha: "ffff111"}, // new inferred commit
		{Sha: "eeee222", TrailerSessions: []string{"other"}}, // foreign — dropped
	})
	if len(merged) != 2 {
		t.Fatalf("merged = %+v", merged)
	}
	if merged[0].Sha != full || !reflect.DeepEqual(merged[0].Evidence, []string{"bash-output", "time-window"}) {
		t.Errorf("merge upgrade failed: %+v", merged[0])
	}
	if !IsConfirmed(merged[0]) {
		t.Error("bash-output commit must stay confirmed")
	}
	if merged[1].Sha != "ffff111" || IsConfirmed(merged[1]) {
		t.Errorf("inferred join failed: %+v", merged[1])
	}
}
