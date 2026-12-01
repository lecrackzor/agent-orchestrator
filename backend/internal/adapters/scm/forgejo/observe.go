package forgejo

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/pkg/contract"
)

const (
	listPageSize = 50
	maxListPages = 10
)

// RepoPRListGuard reports no cache validator: Forgejo serves no ETag for the
// pull listing we use, so every poll reads the list.
func (p *Provider) RepoPRListGuard(_ context.Context, _ ports.SCMRepo, etag string) (ports.SCMGuardResult, error) {
	return ports.SCMGuardResult{ETag: etag}, nil
}

// CommitChecksGuard mirrors RepoPRListGuard for commit statuses.
func (p *Provider) CommitChecksGuard(_ context.Context, _ ports.SCMRepo, headSHA, etag string) (ports.SCMGuardResult, error) {
	return ports.SCMGuardResult{ETag: etag}, nil
}

// ListPRsByRepo lists pull requests updated since updatedAfter, newest first.
func (p *Provider) ListPRsByRepo(ctx context.Context, repo ports.SCMRepo, updatedAfter time.Time) ([]ports.SCMPRObservation, error) {
	var out []ports.SCMPRObservation
	for page := 1; page <= maxListPages; page++ {
		path := fmt.Sprintf("/api/v1/repos/%s/%s/pulls?state=all&sort=recentupdate&limit=%d&page=%d",
			url.PathEscape(repo.Owner), url.PathEscape(repo.Name), listPageSize, page)
		var pulls []apiPull
		if err := p.getJSON(ctx, repo.Host, path, &pulls); err != nil {
			return out, err
		}
		for _, pr := range pulls {
			if !updatedAfter.IsZero() && pr.UpdatedAt != nil && pr.UpdatedAt.Before(updatedAfter) {
				continue
			}
			out = append(out, mapPR(pr))
		}
		if len(pulls) < listPageSize {
			break
		}
	}
	return out, nil
}

// FetchPullRequests returns one observation per ref, positionally aligned.
func (p *Provider) FetchPullRequests(ctx context.Context, refs []ports.SCMPRRef) ([]ports.SCMObservation, error) {
	out := make([]ports.SCMObservation, len(refs))
	now := time.Now().UTC()

	for i, ref := range refs {
		obs := ports.SCMObservation{
			ObservedAt: now,
			Provider:   providerName,
			Host:       ref.Repo.Host,
			Repo:       ref.Repo.Repo,
		}

		var pr apiPull
		path := fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d",
			url.PathEscape(ref.Repo.Owner), url.PathEscape(ref.Repo.Name), ref.Number)
		if err := p.getJSON(ctx, ref.Repo.Host, path, &pr); err != nil {
			obs.Error = err
			out[i] = obs
			continue
		}

		obs.Fetched = true
		obs.PR = mapPR(pr)
		obs.Mergeability = mapMergeability(pr)
		obs.CI = p.fetchCI(ctx, ref.Repo, pr.Head.SHA)
		out[i] = obs
	}
	return out, nil
}

// fetchCI rolls commit statuses into the observer's aggregate CI shape.
func (p *Provider) fetchCI(ctx context.Context, repo ports.SCMRepo, headSHA string) ports.SCMCIObservation {
	if headSHA == "" {
		return ports.SCMCIObservation{Summary: string(contract.CIUnknown)}
	}
	path := fmt.Sprintf("/api/v1/repos/%s/%s/commits/%s/statuses",
		url.PathEscape(repo.Owner), url.PathEscape(repo.Name), url.PathEscape(headSHA))

	var statuses []apiCommitStatus
	if err := p.getJSON(ctx, repo.Host, path, &statuses); err != nil {
		// A failed status read must not become a false "CI failing" nudge.
		return ports.SCMCIObservation{Summary: string(contract.CIUnknown), HeadSHA: headSHA}
	}
	return rollupStatuses(headSHA, statuses)
}

func rollupStatuses(headSHA string, statuses []apiCommitStatus) ports.SCMCIObservation {
	ci := ports.SCMCIObservation{HeadSHA: headSHA, Summary: string(contract.CIUnknown)}
	pending := false

	for _, status := range statuses {
		check := ports.SCMCheckObservation{
			Name:       firstNonEmpty(status.Context, status.Description, "status"),
			Status:     mapCheckStatus(status.Status),
			Conclusion: status.Status,
			URL:        status.TargetURL,
			ProviderID: strconv.FormatInt(status.ID, 10),
		}
		ci.Checks = append(ci.Checks, check)

		switch check.Status {
		case string(contract.PRCheckFailed):
			ci.FailedChecks = append(ci.FailedChecks, check)
		case string(contract.PRCheckQueued), string(contract.PRCheckInProgress):
			pending = true
		}
	}

	switch {
	case len(ci.FailedChecks) > 0:
		ci.Summary = string(contract.CIFailing)
	case pending:
		ci.Summary = string(contract.CIPending)
	case len(ci.Checks) > 0:
		ci.Summary = string(contract.CIPassing)
	default:
		ci.Summary = string(contract.CIUnknown)
	}
	return ci
}

// FetchReviewThreads reads submitted reviews. Forgejo has no per-thread
// resolution model, so Threads stays empty and Partial is true: consumers must
// not read an empty thread list as "every thread resolved".
func (p *Provider) FetchReviewThreads(ctx context.Context, ref ports.SCMPRRef) (ports.SCMReviewObservation, error) {
	path := fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/reviews",
		url.PathEscape(ref.Repo.Owner), url.PathEscape(ref.Repo.Name), ref.Number)

	var reviews []apiReview
	if err := p.getJSON(ctx, ref.Repo.Host, path, &reviews); err != nil {
		return ports.SCMReviewObservation{}, err
	}

	out := ports.SCMReviewObservation{Decision: string(contract.ReviewNone), Partial: true}
	approved, changesRequested := false, false

	for _, review := range reviews {
		state := mapReviewState(review.State)
		switch state {
		case string(contract.ReviewApproved):
			approved = true
		case string(contract.ReviewChangesRequest):
			changesRequested = true
		}
		summary := ports.SCMReviewSummaryObservation{
			ID:        strconv.FormatInt(review.ID, 10),
			Author:    review.User.Login,
			State:     state,
			Body:      review.Body,
			TargetSHA: review.CommitID,
		}
		if review.SubmittedAt != nil {
			summary.SubmittedAt = *review.SubmittedAt
		}
		out.Reviews = append(out.Reviews, summary)
	}

	if changesRequested {
		out.Decision = string(contract.ReviewChangesRequest)
	} else if approved {
		out.Decision = string(contract.ReviewApproved)
	}
	return out, nil
}

// FetchFailedCheckLogTail is unsupported: Forgejo exposes Actions job logs by
// job id, not through the commit status payload this adapter holds.
func (p *Provider) FetchFailedCheckLogTail(_ context.Context, _ ports.SCMRepo, _ ports.SCMCheckObservation) (string, error) {
	return "", nil
}

// --- mapping ----------------------------------------------------------------

func mapPR(pr apiPull) ports.SCMPRObservation {
	state := string(contract.PRStateOpen)
	switch {
	case pr.Merged:
		state = string(contract.PRStateMerged)
	case pr.Draft:
		state = string(contract.PRStateDraft)
	case strings.EqualFold(pr.State, "closed"):
		state = string(contract.PRStateClosed)
	}

	obs := ports.SCMPRObservation{
		ProviderID:      strconv.FormatInt(pr.ID, 10),
		URL:             pr.HTMLURL,
		HTMLURL:         pr.HTMLURL,
		Number:          pr.Number,
		State:           state,
		Draft:           pr.Draft,
		Merged:          pr.Merged,
		Closed:          strings.EqualFold(pr.State, "closed") && !pr.Merged,
		SourceBranch:    pr.Head.Ref,
		HeadRepo:        pr.Head.Repo.FullName,
		BaseRepo:        pr.Base.Repo.FullName,
		HeadFromFork:    isFork(pr),
		TargetBranch:    pr.Base.Ref,
		HeadSHA:         pr.Head.SHA,
		BaseSHA:         pr.Base.SHA,
		Title:           pr.Title,
		Additions:       pr.Additions,
		Deletions:       pr.Deletions,
		ChangedFiles:    pr.ChangedFiles,
		Author:          pr.User.Login,
		AuthorAvatarURL: pr.User.AvatarURL,
		ProviderState:   pr.State,
	}
	if pr.CreatedAt != nil {
		obs.CreatedAtProvider = *pr.CreatedAt
	}
	if pr.UpdatedAt != nil {
		obs.UpdatedAtProvider = *pr.UpdatedAt
	}
	if pr.MergedAt != nil {
		obs.MergedAtProvider = *pr.MergedAt
	}
	if pr.ClosedAt != nil {
		obs.ClosedAtProvider = *pr.ClosedAt
	}
	return obs
}

// mapMergeability is deliberately conservative. Forgejo reports mergeable=false
// both for real conflicts and while it is still computing, so false maps to
// unknown rather than conflicting: a wrong conflict verdict would send an agent
// chasing a problem that does not exist.
func mapMergeability(pr apiPull) ports.SCMMergeabilityObservation {
	if pr.Merged || strings.EqualFold(pr.State, "closed") {
		return ports.SCMMergeabilityObservation{State: string(contract.MergeUnknown)}
	}
	if pr.Mergeable {
		return ports.SCMMergeabilityObservation{State: string(contract.MergeMergeable), Mergeable: true}
	}
	return ports.SCMMergeabilityObservation{State: string(contract.MergeUnknown)}
}

func isFork(pr apiPull) bool {
	head, base := pr.Head.Repo.FullName, pr.Base.Repo.FullName
	return head != "" && base != "" && !strings.EqualFold(head, base)
}

func mapCheckStatus(raw string) string {
	switch strings.ToLower(raw) {
	case "success":
		return string(contract.PRCheckPassed)
	case "failure", "error":
		return string(contract.PRCheckFailed)
	case "pending":
		return string(contract.PRCheckQueued)
	case "warning":
		return string(contract.PRCheckSkipped)
	default:
		return string(contract.PRCheckUnknown)
	}
}

func mapReviewState(raw string) string {
	switch strings.ToUpper(raw) {
	case "APPROVED":
		return string(contract.ReviewApproved)
	case "REQUEST_CHANGES":
		return string(contract.ReviewChangesRequest)
	default:
		return string(contract.ReviewNone)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
