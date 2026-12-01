package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/pkg/contract"
)

func testProvider(t *testing.T, handler http.HandlerFunc) (*Provider, ports.SCMRepo) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProvider(Config{Token: "test", Scheme: "http", Hosts: []string{u.Host}, DefaultHost: u.Host})
	if err != nil {
		t.Fatal(err)
	}
	return p, ports.SCMRepo{Provider: providerName, Host: u.Host, Owner: "jordan", Name: "android", Repo: "jordan/android"}
}

func TestFetchPullRequestsMapsPRAndCI(t *testing.T) {
	p, repo := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls/7"):
			fmt.Fprint(w, `{
				"id": 4242, "number": 7, "state": "open", "title": "Economy sim",
				"html_url": "http://host/jordan/android/pulls/7",
				"merged": false, "draft": false, "mergeable": true,
				"additions": 120, "deletions": 3, "changed_files": 5,
				"created_at": "2026-11-29T10:00:00Z", "updated_at": "2026-11-29T11:00:00Z",
				"user": {"login": "jordan", "avatar_url": "http://host/avatar.png"},
				"head": {"ref": "economy-sim", "sha": "abc123", "repo": {"full_name": "jordan/android"}},
				"base": {"ref": "main", "sha": "def456", "repo": {"full_name": "jordan/android"}}
			}`)
		case strings.HasSuffix(r.URL.Path, "/commits/abc123/statuses"):
			fmt.Fprint(w, `[
				{"id": 1, "status": "success", "context": "build", "target_url": "http://ci/1"},
				{"id": 2, "status": "failure", "context": "test", "target_url": "http://ci/2"}
			]`)
		default:
			http.NotFound(w, r)
		}
	})

	ref := ports.SCMPRRef{Repo: repo, Number: 7, URL: "http://host/jordan/android/pulls/7"}
	obs, err := p.FetchPullRequests(context.Background(), []ports.SCMPRRef{ref})
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 1 {
		t.Fatalf("want 1 observation, got %d", len(obs))
	}

	got := obs[0]
	if !got.Fetched {
		t.Fatalf("Fetched = false, error = %v", got.Error)
	}
	if got.PR.State != string(contract.PRStateOpen) {
		t.Errorf("state = %q", got.PR.State)
	}
	if got.PR.SourceBranch != "economy-sim" || got.PR.TargetBranch != "main" {
		t.Errorf("branches = %q -> %q", got.PR.SourceBranch, got.PR.TargetBranch)
	}
	if got.PR.HeadSHA != "abc123" {
		t.Errorf("head sha = %q", got.PR.HeadSHA)
	}
	if got.PR.Author != "jordan" || got.PR.ChangedFiles != 5 {
		t.Errorf("author/files = %q/%d", got.PR.Author, got.PR.ChangedFiles)
	}
	if got.PR.HeadFromFork {
		t.Error("same-repo PR must not be flagged as a fork")
	}
	if got.CI.Summary != string(contract.CIFailing) {
		t.Errorf("ci summary = %q, want failing", got.CI.Summary)
	}
	if len(got.CI.FailedChecks) != 1 || got.CI.FailedChecks[0].Name != "test" {
		t.Errorf("failed checks = %+v", got.CI.FailedChecks)
	}
	if got.Mergeability.State != string(contract.MergeMergeable) {
		t.Errorf("mergeability = %q", got.Mergeability.State)
	}
}

func TestFetchPullRequestsAlignsMissingPR(t *testing.T) {
	p, repo := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	refs := []ports.SCMPRRef{
		{Repo: repo, Number: 1},
		{Repo: repo, Number: 2},
	}
	obs, err := p.FetchPullRequests(context.Background(), refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != len(refs) {
		t.Fatalf("alignment broken: %d observations for %d refs", len(obs), len(refs))
	}
	for i := range obs {
		if obs[i].Fetched {
			t.Errorf("observation %d should not be Fetched", i)
		}
		if obs[i].Error == nil {
			t.Errorf("observation %d should carry an error", i)
		}
	}
}

func TestRollupStatuses(t *testing.T) {
	cases := []struct {
		name     string
		statuses []apiCommitStatus
		want     string
	}{
		{"empty", nil, string(contract.CIUnknown)},
		{"all passing", []apiCommitStatus{{Status: "success"}}, string(contract.CIPassing)},
		{"pending", []apiCommitStatus{{Status: "pending"}}, string(contract.CIPending)},
		{"failure wins", []apiCommitStatus{{Status: "success"}, {Status: "failure"}}, string(contract.CIFailing)},
		{"error is failure", []apiCommitStatus{{Status: "error"}}, string(contract.CIFailing)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rollupStatuses("sha", tc.statuses).Summary; got != tc.want {
				t.Fatalf("summary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFetchReviewThreads(t *testing.T) {
	p, repo := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[
			{"id": 11, "state": "APPROVED", "body": "looks fine", "commit_id": "abc",
			 "user": {"login": "reviewer"}, "submitted_at": "2026-11-29T10:00:00Z"},
			{"id": 12, "state": "REQUEST_CHANGES", "body": "fix the curve", "commit_id": "abc",
			 "user": {"login": "auditor"}, "submitted_at": "2026-11-29T10:30:00Z"}
		]`)
	})

	got, err := p.FetchReviewThreads(context.Background(), ports.SCMPRRef{Repo: repo, Number: 7})
	if err != nil {
		t.Fatal(err)
	}
	if got.Decision != string(contract.ReviewChangesRequest) {
		t.Errorf("decision = %q", got.Decision)
	}
	if len(got.Reviews) != 2 || got.Reviews[1].Author != "auditor" {
		t.Fatalf("reviews = %+v", got.Reviews)
	}
	if !got.Partial {
		t.Error("Partial must be true: Forgejo has no thread-resolution model")
	}
}
