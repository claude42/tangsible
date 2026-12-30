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
	switch engine {
	case "":
		engine = "podman"
	case "container":
		return "not logged in? run: container registry login " + registry
	}
	return "not logged in? run: " + engine + " login " + registry
}

// KeychainFailure is whether Apple's container could not read its login from
// the macOS keychain (seen: "error querying keychain for HOST (cause:
// ... status: -25308 ...)", errSecInteractionNotAllowed: the keychain is
// locked, or the session - SSH, a sandbox - may not ask to unlock it).
func KeychainFailure(output string) bool {
	return strings.Contains(output, "error querying keychain")
}

// KeychainHint is the line shown after a KeychainFailure.
func KeychainHint() string {
	return "Apple's container cannot read its own registry login from the keychain (a known bug: " + appleKeychainIssue + ")"
}

// appleKeychainIssue is Apple's issue for the keychain bug that keeps
// `container image push` from logging in; the fix moves the credential read
// into the CLI (apple/container PR #1874).
const appleKeychainIssue = "https://github.com/apple/container/issues/254"

// AppleRefusal is why `ee push` refuses Apple's container, for now: its push
// fails before it reaches the registry whenever a login is stored (checked
// on container 1.8.0, both Homebrew's build and Apple's signed package, with
// the images helper allowed on the keychain entry: still -25308). pushApple
// is ready for when Apple's fix is released; drop the refusal then, and check
// the digest it reports against the registry.
const AppleRefusal = "ee push cannot use Apple's container yet: its push cannot read the registry login from the macOS keychain (error -25308, a known bug: " + appleKeychainIssue + ")\n" +
	"hint: until Apple's fix is released, push from a machine with podman or docker"
