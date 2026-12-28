package eepush

import "strings"

// AuthFailure is whether the engine's output says the push was refused for lack of
// a login. Only the wording seen from a real registry (registry:2 with
// htpasswd) is matched; other registries word it differently, and no hint is
// better than a wrong one. podman says "... : authentication required" with
// no login and with wrong credentials; docker says "no basic auth credentials"
// with no login and "unauthorized: authentication required" with wrong ones.
func AuthFailure(output string) bool {
	o := strings.ToLower(output)
	return strings.Contains(o, "authentication required") || strings.Contains(o, "no basic auth credentials")
}

// LoginHint is the line shown after an authentication failure for registry.
func LoginHint(engine, registry string) string {
	if engine == "" {
		engine = "podman"
	}
	return "not logged in? run: " + engine + " login " + registry
}
