package mcp

// The codes of rdns-lookup's tool errors beside mcptool's own
// invalid_arguments, missing_argument and internal_error (ADR-0002).
// usage.md's recovery table lists every one; usage_test.go pins that.
const (
	CodeRateLimited  = "rate_limited"  // ip.thc.org's request budget is spent
	CodeNetworkError = "network_error" // ip.thc.org could not be reached or answered badly
)
