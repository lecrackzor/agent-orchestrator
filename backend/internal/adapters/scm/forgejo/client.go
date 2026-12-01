package forgejo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Forgejo's /api/v1 is Gitea's schema, which is deliberately GitHub-shaped.
// Only the fields this adapter maps are declared; unknown fields are ignored.

type apiUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

type apiRepoName struct {
	FullName string `json:"full_name"`
}

type apiBranch struct {
	Ref  string      `json:"ref"`
	SHA  string      `json:"sha"`
	Repo apiRepoName `json:"repo"`
}

type apiPull struct {
	ID           int64      `json:"id"`
	Number       int        `json:"number"`
	State        string     `json:"state"`
	Title        string     `json:"title"`
	HTMLURL      string     `json:"html_url"`
	Merged       bool       `json:"merged"`
	MergedAt     *time.Time `json:"merged_at"`
	ClosedAt     *time.Time `json:"closed_at"`
	CreatedAt    *time.Time `json:"created_at"`
	UpdatedAt    *time.Time `json:"updated_at"`
	User         apiUser    `json:"user"`
	Head         apiBranch  `json:"head"`
	Base         apiBranch  `json:"base"`
	Mergeable    bool       `json:"mergeable"`
	Draft        bool       `json:"draft"`
	Additions    int        `json:"additions"`
	Deletions    int        `json:"deletions"`
	ChangedFiles int        `json:"changed_files"`
}

// apiCommitStatus is one commit status entry. Forgejo reports CI through
// commit statuses; a pipeline job appears as a status with context and state.
type apiCommitStatus struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	Context     string `json:"context"`
	TargetURL   string `json:"target_url"`
	Description string `json:"description"`
}

type apiReview struct {
	ID          int64      `json:"id"`
	User        apiUser    `json:"user"`
	State       string     `json:"state"`
	Body        string     `json:"body"`
	SubmittedAt *time.Time `json:"submitted_at"`
	CommitID    string     `json:"commit_id"`
}

// doJSON performs one authenticated request and decodes the response.
func (p *Provider) doJSON(ctx context.Context, host, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, p.baseURL(host)+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "token "+p.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ports.ErrSCMNotFound
	case resp.StatusCode == http.StatusForbidden:
		return ports.ErrSCMForbidden
	case resp.StatusCode == http.StatusConflict:
		return ports.ErrSCMRejected
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("forgejo: %s %s: %s: %s", method, path, resp.Status, bytes.TrimSpace(detail))
	}

	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (p *Provider) getJSON(ctx context.Context, host, path string, out any) error {
	return p.doJSON(ctx, host, http.MethodGet, path, nil, out)
}

func (p *Provider) postJSON(ctx context.Context, host, path string, body, out any) error {
	return p.doJSON(ctx, host, http.MethodPost, path, body, out)
}
