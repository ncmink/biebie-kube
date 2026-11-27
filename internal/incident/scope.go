package incident

// Scope limits what Explain may read for MCP and other exporters.
type Scope struct {
	// NamespaceScoped when true blocks cluster-wide collectors such as Overview.
	NamespaceScoped bool
}