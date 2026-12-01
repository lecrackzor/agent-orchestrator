//go:build integration

package forgejo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// TestLiveForgejo exercises the adapter against a real instance. Run with:
//
//	AO_FORGEJO_ALLOWED_HOSTS=host:port AO_FORGEJO_HOST=host:port \
//	AO_FORGEJO_TOKEN=... AO_FORGEJO_SCHEME=http \
//	AO_TEST_OWNER=jordan AO_TEST_NAME=android \
//	go test -tags integration -run TestLiveForgejo -v ./internal/adapters/scm/forgejo/
func TestLiveForgejo(t *testing.T) {
	cfg, err := FromEnv()
	if err != nil {
		t.Skip("forgejo env not configured:", err)
	}
	provider, err := NewProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	identity, err := provider.AuthenticatedIdentity(ctx)
	if err != nil {
		t.Fatalf("AuthenticatedIdentity: %v", err)
	}
	if identity.Login == "" {
		t.Fatal("identity login is empty")
	}
	t.Logf("authenticated as %s", identity.Login)

	owner, name := os.Getenv("AO_TEST_OWNER"), os.Getenv("AO_TEST_NAME")
	if owner == "" || name == "" {
		t.Skip("set AO_TEST_OWNER and AO_TEST_NAME to list pulls")
	}
	repo := ports.SCMRepo{
		Provider: providerName,
		Host:     cfg.DefaultHost,
		Owner:    owner,
		Name:     name,
		Repo:     owner + "/" + name,
	}

	pulls, err := provider.ListPRsByRepo(ctx, repo, time.Time{})
	if err != nil {
		t.Fatalf("ListPRsByRepo: %v", err)
	}
	t.Logf("listed %d pull request(s) in %s", len(pulls), repo.Repo)

	if len(pulls) == 0 {
		return
	}
	ref := ports.SCMPRRef{Repo: repo, Number: pulls[0].Number, URL: pulls[0].URL}
	obs, err := provider.FetchPullRequests(ctx, []ports.SCMPRRef{ref})
	if err != nil {
		t.Fatalf("FetchPullRequests: %v", err)
	}
	if len(obs) != 1 || !obs[0].Fetched {
		t.Fatalf("observation not fetched: %+v", obs)
	}
	t.Logf("PR #%d state=%s ci=%s mergeability=%s",
		obs[0].PR.Number, obs[0].PR.State, obs[0].CI.Summary, obs[0].Mergeability.State)

	reviews, err := provider.FetchReviewThreads(ctx, ref)
	if err != nil {
		t.Fatalf("FetchReviewThreads: %v", err)
	}
	t.Logf("reviews=%d decision=%s partial=%v", len(reviews.Reviews), reviews.Decision, reviews.Partial)
}
