package forgejo

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// providerName is the routing key recorded in ports.SCMRepo.Provider and used
// by the multi provider to dispatch.
const providerName = "forgejo"

// Provider implements scmobserve.Provider for Forgejo and Gitea hosts.
type Provider struct {
	cfg    Config
	client *http.Client
}

// NewProvider validates the config and returns a usable provider.
func NewProvider(cfg Config) (*Provider, error) {
	if strings.TrimSpace(cfg.Token) == "" || len(cfg.Hosts) == 0 {
		return nil, ErrNoCredentials
	}
	return &Provider{cfg: cfg, client: &http.Client{Timeout: 20 * time.Second}}, nil
}

// ParseRepository maps a git remote onto a provider-neutral repository. It
// accepts the forms this repository uses:
//
//	forgejo:jordan/android.git                 (insteadOf alias)
//	ssh://git@host:port/jordan/android.git
//	https://host/jordan/android.git
//	git@host:jordan/android.git
//
// Hosts outside Config.Hosts are rejected so the multi provider can dispatch
// between Forgejo and GitHub without ambiguity.
func (p *Provider) ParseRepository(remote string) (ports.SCMRepo, bool) {
	host, path, ok := splitRemote(strings.TrimSpace(remote))
	if !ok {
		return ports.SCMRepo{}, false
	}
	if host == "" {
		// A hostless alias needs an explicit API host; a git remote can point at
		// the SSH port while the API lives elsewhere.
		if p.cfg.DefaultHost == "" {
			return ports.SCMRepo{}, false
		}
		host = p.cfg.DefaultHost
	}
	if !p.hostAllowed(host) {
		// An SSH alias ("ssh://forgejo/owner/repo") names the transport, not the
		// API host. Resolve it to the configured API host when it is a declared
		// alias, or when it is a bare hostname (no dot, not localhost) and a
		// default host is configured - a real SCM host always has a domain.
		switch {
		case p.cfg.isSSHHost(host) && p.cfg.DefaultHost != "":
			host = p.cfg.DefaultHost
		case p.cfg.DefaultHost != "" && !strings.Contains(host, ".") && !strings.EqualFold(host, "localhost"):
			host = p.cfg.DefaultHost
		default:
			return ports.SCMRepo{}, false
		}
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return ports.SCMRepo{}, false
	}
	return ports.SCMRepo{
		Provider: providerName,
		Host:     host,
		Owner:    parts[0],
		Name:     parts[1],
		Repo:     parts[0] + "/" + parts[1],
	}, true
}

func splitRemote(remote string) (host, path string, ok bool) {
	if remote == "" {
		return "", "", false
	}
	if strings.HasPrefix(remote, "forgejo:") {
		return "", strings.TrimPrefix(remote, "forgejo:"), true
	}
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return "", "", false
		}
		return u.Host, u.Path, true
	}
	if at := strings.Index(remote, "@"); at >= 0 {
		rest := remote[at+1:]
		if colon := strings.Index(rest, ":"); colon > 0 {
			return rest[:colon], rest[colon+1:], true
		}
	}
	return "", "", false
}

func (p *Provider) hostAllowed(host string) bool {
	for _, allowed := range p.cfg.Hosts {
		if strings.EqualFold(allowed, host) {
			return true
		}
	}
	return false
}

func (p *Provider) baseURL(host string) string {
	return p.cfg.Scheme + "://" + host
}

// SCMCredentialsAvailable reports whether the adapter has a token.
func (p *Provider) SCMCredentialsAvailable(context.Context) (bool, error) {
	return p.cfg.Token != "", nil
}

// AuthenticatedIdentity calls /api/v1/user to identify the token's account.
func (p *Provider) AuthenticatedIdentity(ctx context.Context) (ports.SCMIdentity, error) {
	var user apiUser
	if err := p.getJSON(ctx, p.cfg.DefaultHost, "/api/v1/user", &user); err != nil {
		return ports.SCMIdentity{}, err
	}
	return ports.SCMIdentity{Login: user.Login, Human: true}, nil
}
