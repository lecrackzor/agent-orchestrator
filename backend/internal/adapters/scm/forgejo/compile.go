package forgejo

import scmobserve "github.com/aoagents/agent-orchestrator/backend/internal/observe/scm"

// The observer consumes this interface; asserting it here turns a missing or
// renamed method into a build failure in this package instead of a runtime
// surprise when the provider is registered.
var _ scmobserve.Provider = (*Provider)(nil)
