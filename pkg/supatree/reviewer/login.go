package reviewer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/panamafrancis/supatree/pkg/supatree"
)

// loginRetry is how long runs pause after one could not log in to its model:
// long enough not to spend a run a round on a login that is still broken,
// short enough that a fixed one is noticed soon.
const loginRetry = 15 * time.Minute

// loginFailed reports whether a headless run's log shows the agent could not
// authenticate — an expired login, a revoked token. That is no fault of the
// pull requests it was given, and every run fails the same way until someone
// logs in again, so it must not count against them.
func loginFailed(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.Contains(line, []byte("authentication_failed")) {
			continue
		}
		var ev struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(line, &ev) == nil && ev.Error == "authentication_failed" {
			return true
		}
	}
	// A log that cannot be read to the end leaves the run what it looks like:
	// a failed attempt.
	_ = sc.Err()
	return false
}

// pauseForLogin holds off new runs for loginRetry and, once per outage, says
// so in a notification: a person has to log in again, and until then every
// run would fail the same way.
func (r *Reviewer) pauseForLogin(keys []string, tree, log string) {
	now := time.Now()
	r.mu.Lock()
	r.loginPausedUntil = now.Add(loginRetry)
	first := !r.loginDown
	r.loginDown = true
	r.mu.Unlock()
	r.logf("reviewer: %s: %s: the agent could not log in (log %s) — no attempt counted; no reviews start until %s. Log the model in again (claude: `claude setup-token`, then give the watcher CLAUDE_CODE_OAUTH_TOKEN)",
		tree, strings.Join(keys, ", "), log, r.loginPausedUntil.Format(time.TimeOnly))
	if first {
		_ = supatree.AppendNotification(supatree.Event{
			Kind: supatree.EventReviewFailed, Tree: tree, Mode: supatree.ModeReviewing,
			Text: fmt.Sprintf("reviews paused: the reviewer's agent could not log in (log %s)", log),
		})
	}
}

// loginWorked ends an outage once a run got past logging in.
func (r *Reviewer) loginWorked() {
	r.mu.Lock()
	was := r.loginDown
	r.loginDown, r.loginPausedUntil = false, time.Time{}
	r.mu.Unlock()
	if was {
		r.logf("reviewer: the agent logs in again; reviews resume")
	}
}

// loginPaused reports whether runs are held off after a login failure.
func (r *Reviewer) loginPaused(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return now.Before(r.loginPausedUntil)
}

// withoutRuns drops the actions that would start a run, and the creates that
// exist to make one: a tree made now would only wait. Adds and reaps go on.
func withoutRuns(actions []Action) []Action {
	var out []Action
	for _, a := range actions {
		if a.Kind == ActRun || a.Kind == ActCreate {
			continue
		}
		out = append(out, a)
	}
	return out
}
