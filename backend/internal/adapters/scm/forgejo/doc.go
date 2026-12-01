// Package forgejo implements the provider-neutral SCM contracts in
// backend/internal/ports for Forgejo (and Gitea) hosts.
//
// The GitHub and GitLab adapters are the templates: Forgejo's /api/v1 surface
// is deliberately GitHub-shaped for pulls, reviews and commit statuses, so the
// mapping is mostly mechanical. This adapter is maintained in the
// orchestrator-forgejo fork and is not part of upstream.
package forgejo
