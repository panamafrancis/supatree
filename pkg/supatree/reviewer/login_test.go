package reviewer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/panamafrancis/supatree/pkg/supatree"
	"github.com/panamafrancis/workbench/pkg/testutil"
)

func TestLoginFailed(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// What claude -p wrote when its OAuth session had expired.
	expired := write("expired.jsonl", `  nono v0.81.0
{"type":"system","subtype":"init","apiKeySource":"none"}
{"type":"assistant","message":{"content":[{"type":"text","text":"Failed to authenticate: OAuth session expired and could not be refreshed"}]},"error":"authentication_failed","is_api_error_message":true}
{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate: OAuth session expired and could not be refreshed"}
`)
	if !loginFailed(expired) {
		t.Error("an expired login was not recognised")
	}
	// A review that merely talks about authentication is not a failed login.
	ok := write("ok.jsonl", `{"type":"assistant","message":{"content":[{"type":"text","text":"this PR maps authentication_failed to a 401"}]}}
{"type":"result","subtype":"success","is_error":false}
`)
	if loginFailed(ok) {
		t.Error("a run that logged in counted as a failed login")
	}
	if loginFailed(filepath.Join(dir, "missing.jsonl")) {
		t.Error("a missing log counted as a failed login")
	}
}

// A failed login pauses runs and notifies once per outage, counts no attempt,
// and a run that logs in again ends the pause.
func TestPauseForLogin(t *testing.T) {
	testutil.IsolateHome(t)
	if err := supatree.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	r := &Reviewer{}
	r.pauseForLogin([]string{apiPR}, "rv-api-1", "a.jsonl")
	r.pauseForLogin([]string{apiPR}, "rv-api-1", "b.jsonl")
	if !r.loginPaused(time.Now()) || r.loginPaused(time.Now().Add(loginRetry+time.Second)) {
		t.Errorf("paused until %v, want for %v", r.loginPausedUntil, loginRetry)
	}
	data, err := os.ReadFile(supatree.NotifyPath())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "could not log in"); n != 1 {
		t.Errorf("%d notifications for one outage, want 1:\n%s", n, data)
	}
	st, err := LoadState()
	if err != nil {
		t.Fatal(err)
	}
	if ps := st.PRs[apiPR]; ps != nil && (ps.Attempts != 0 || !ps.GaveUpAt.IsZero()) {
		t.Errorf("state = %+v, want no attempt counted", ps)
	}
	r.loginWorked()
	if r.loginPaused(time.Now()) || r.loginDown {
		t.Error("a run that logged in did not end the pause")
	}
}

func TestWithoutRuns(t *testing.T) {
	got := withoutRuns([]Action{
		{Kind: ActRun, Tree: "rv-a"},
		{Kind: ActCreate, PRs: []string{apiPR}},
		{Kind: ActAdd, Tree: "rv-b"},
		{Kind: ActReap, Tree: "rv-c"},
	})
	if len(got) != 2 || got[0].Kind != ActAdd || got[1].Kind != ActReap {
		t.Errorf("withoutRuns kept %+v, want the add and the reap", got)
	}
}
