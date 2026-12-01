package forgejo

import (
	"errors"
	"os"
	"strings"
)

// Environment variables read by FromEnv. Names mirror the GitLab adapter's
// AO_GITLAB_ALLOWED_HOSTS / AO_GITLAB_HOST_TOKENS convention so operators only
// learn one scheme.
const (
	// EnvAllowedHosts is a comma-separated list of Forgejo hosts to accept,
	// optionally with a port, without scheme. Example:
	// "192.168.1.116:30142,git.example.com".
	EnvAllowedHosts = "AO_FORGEJO_ALLOWED_HOSTS"
	// EnvToken is the access token used for API calls.
	EnvToken = "AO_FORGEJO_TOKEN"
	// EnvHost is the API host that a hostless remote alias resolves to, for
	// example "192.168.1.116:30142". Needed because a git remote can alias the
	// SSH endpoint (port 30143) while the API lives on another port.
	EnvHost = "AO_FORGEJO_HOST"
	// EnvSSHHosts lists SSH host aliases that map onto EnvHost. A git remote can
	// be "ssh://forgejo/owner/repo.git" where "forgejo" is only an SSH alias,
	// while the API is reached at a concrete host:port.
	EnvSSHHosts = "AO_FORGEJO_SSH_HOSTS"
	// EnvBaseURLScheme overrides the scheme used for API calls (http or https).
	// Defaults to http for private-network hosts, https otherwise.
	EnvBaseURLScheme = "AO_FORGEJO_SCHEME"
)

// ErrNoCredentials reports that the adapter is not configured. The daemon logs
// it and continues without the provider, which is how the other adapters
// degrade.
var ErrNoCredentials = errors.New("forgejo: no credentials configured")

// Config is everything the adapter needs to talk to one or more hosts.
type Config struct {
	Token       string
	Hosts       []string
	SSHHosts    []string
	DefaultHost string
	Scheme      string
}

// isSSHHost reports whether host is a configured SSH alias for the API host.
func (c Config) isSSHHost(host string) bool {
	for _, alias := range c.SSHHosts {
		if strings.EqualFold(alias, host) {
			return true
		}
	}
	return false
}

// FromEnv builds a Config from the environment, returning ErrNoCredentials when
// either the host list or the token is missing.
func FromEnv() (Config, error) {
	hosts := splitList(os.Getenv(EnvAllowedHosts))
	token := strings.TrimSpace(os.Getenv(EnvToken))
	if len(hosts) == 0 || token == "" {
		return Config{}, ErrNoCredentials
	}
	scheme := strings.TrimSpace(os.Getenv(EnvBaseURLScheme))
	if scheme == "" {
		scheme = "http"
	}
	defaultHost := strings.TrimSpace(os.Getenv(EnvHost))
	if defaultHost == "" && len(hosts) == 1 {
		defaultHost = hosts[0]
	}
	sshHosts := splitList(os.Getenv(EnvSSHHosts))
	return Config{Token: token, Hosts: hosts, SSHHosts: sshHosts, DefaultHost: defaultHost, Scheme: scheme}, nil
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}
