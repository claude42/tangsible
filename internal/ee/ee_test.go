package ee

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func existsIn(paths ...string) func(string) bool {
	set := map[string]bool{}
	for _, p := range paths {
		set[p] = true
	}
	return func(p string) bool { return set[p] }
}

// base is a podman run as the host user (run_as_root = false): most tests
// are about that mode's mounts and home; the root modes set their own.
func base() Inputs {
	return Inputs{
		Config: Config{Image: "img:1", HostUser: true},
		Cwd:    "/home/u/proj",
		Exists: existsIn(),
	}
}

func build(t *testing.T, in Inputs) *Plan {
	t.Helper()
	p, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return p
}

func hasPair(argv []string, flag, val string) bool {
	for i := 0; i+1 < len(argv); i++ {
		if argv[i] == flag && argv[i+1] == val {
			return true
		}
	}
	return false
}

func tail(p *Plan) []string {
	for i, a := range p.Argv {
		if a == "ansible-playbook" {
			return p.Argv[i:]
		}
	}
	return nil
}

// podman with run_as_root = false: the host user, through keep-id.
func TestBuildMinimal(t *testing.T) {
	in := base()
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	p := build(t, in)
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--userns=keep-id",
		"--passwd-entry=$USERNAME:*:$UID:$GID:tangsible:/runner/home:/bin/sh",
		"--tmpfs", "/runner/home:rw,mode=1777",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-e", "HOME=/runner/home", "img:1", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
}

func TestBuildErrors(t *testing.T) {
	cases := map[string]func(*Inputs){
		"engine":     func(in *Inputs) { in.Engine = "lxc" },
		"no image":   func(in *Inputs) { in.Image = "" },
		"selinux":    func(in *Inputs) { in.SELinux = "maybe" },
		"relative":   func(in *Inputs) { in.Cwd = "proj" },
		"mount":      func(in *Inputs) { in.ExtraMounts = []string{"nocolon"} },
		"mount ro":   func(in *Inputs) { in.ExtraMounts = []string{"/a:/b:zz"} },
		"system dir": func(in *Inputs) { in.Cwd = "/usr/share/proj" },
		"no common dir": func(in *Inputs) {
			in.Cwd = "/home/u/proj"
			in.Playbook = "/srv/site.yml"
		},
	}
	for name, mod := range cases {
		in := base()
		mod(&in)
		if _, err := Build(in); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestMountRoot(t *testing.T) {
	cases := []struct {
		name, cwd, playbook, root string
	}{
		{"playbook in cwd", "/h/p", "site.yml", "/h/p"},
		{"playbook in subdir", "/h/p", "pb/site.yml", "/h/p"},
		{"playbook above cwd", "/h/p/sub", "../site.yml", "/h/p"},
		{"sibling dir", "/h/p/a", "../b/site.yml", "/h/p"},
		{"absolute playbook", "/h/p", "/h/p/x/site.yml", "/h/p"},
		{"playbook above, absolute", "/h/p/a/b", "/h/q/site.yml", "/h"},
	}
	for _, c := range cases {
		in := base()
		in.Cwd, in.Playbook = c.cwd, c.playbook
		p := build(t, in)
		// The root is mounted at its own path, and the working directory
		// and the playbook argument stay exactly as given.
		if want := (Mount{Host: c.root, Container: c.root}); !reflect.DeepEqual(p.Mounts[0], want) {
			t.Errorf("%s: root mount = %+v, want %+v", c.name, p.Mounts[0], want)
		}
		if p.Workdir != c.cwd {
			t.Errorf("%s: workdir = %s, want %s", c.name, p.Workdir, c.cwd)
		}
		if got := tail(p)[1]; got != c.playbook {
			t.Errorf("%s: playbook = %s, want %s", c.name, got, c.playbook)
		}
	}
}

func TestCommandAndScratch(t *testing.T) {
	in := base()
	in.Command = "ansible-doc"
	in.Args = []string{"ansible.builtin.copy"}
	p := build(t, in)
	if got := tail(p); got != nil {
		t.Errorf("found ansible-playbook in %q", p.Argv)
	}
	if n := len(p.Argv); p.Argv[n-2] != "ansible-doc" || p.Argv[n-1] != "ansible.builtin.copy" {
		t.Errorf("argv tail = %q", p.Argv[len(p.Argv)-3:])
	}

	// A stub playbook in a scratch dir needs no further mount; the dir is
	// mounted read-write at its own path.
	in = base()
	in.Scratch = []string{"/tmp/tangsible-resolve-1"}
	in.Playbook = "/tmp/tangsible-resolve-1/stub.yml"
	in.Args = []string{"--extra-vars", "@/tmp/tangsible-resolve-1/vars.json"}
	in.Exists = existsIn("/tmp/tangsible-resolve-1/stub.yml", "/tmp/tangsible-resolve-1/vars.json")
	p = build(t, in)
	if !hasPair(p.Argv, "-v", "/tmp/tangsible-resolve-1:/tmp/tangsible-resolve-1") {
		t.Errorf("scratch not mounted rw: %q", p.Argv)
	}
	mounts := 0
	for _, mt := range p.Mounts {
		if strings.HasPrefix(mt.Host, "/tmp/") {
			mounts++
		}
	}
	if mounts != 1 || len(p.Warnings) != 0 {
		t.Errorf("mounts = %v, warnings = %q", p.Mounts, p.Warnings)
	}
}

// A path inside the container that tangsible itself mounted (the callback
// plugin, passed to the Variables crawl's python) is not a host path to warn about.
func TestContainerPluginPathIsNotWarnedAbout(t *testing.T) {
	in := base()
	in.Command = "python3"
	in.Args = []string{"-c", "print()", ContainerPlugin + "/tangsible_events.py", "host1"}
	p := build(t, in)
	if len(p.Warnings) != 0 {
		t.Errorf("warnings = %q", p.Warnings)
	}
	in.Args = []string{"-c", "print()", "/some/host/path"}
	if p := build(t, in); len(p.Warnings) != 1 {
		t.Errorf("a host-looking path must still warn: %q", p.Warnings)
	}
}

func TestNoPlaybook(t *testing.T) {
	in := base()
	in.Args = []string{"--version"}
	p := build(t, in)
	if got := tail(p); !reflect.DeepEqual(got, []string{"ansible-playbook", "--version"}) {
		t.Errorf("tail = %q", got)
	}
}

func TestReadOnlyProject(t *testing.T) {
	in := base()
	in.ReadOnly = true
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/proj:/home/u/proj:ro") {
		t.Errorf("argv = %q", p.Argv)
	}
}

func TestArgMounting(t *testing.T) {
	in := base()
	in.Playbook = "site.yml"
	in.Exists = existsIn(
		"/home/u/proj/inv/hosts", "/etc/ans/outside.ini", "/home/u/vault.txt",
		"/home/u/proj/vars.yml", "/home/u/proj/lib", "/home/u/key",
	)
	in.Args = []string{
		"-i", "inv/hosts,localhost,/etc/ans/outside.ini",
		"--inventory=localhost,",
		"-e", "@vars.yml", "-e", "k=v", "-e@vars.yml", "--extra-vars=@/home/u/vault.txt",
		"--vault-password-file", "/home/u/vault.txt",
		"--private-key=/home/u/key",
		"-M", "lib:/nonexistent",
		"--limit", "@vars.yml", "--limit", "web",
		"--vault-id", "dev@/home/u/vault.txt", "--vault-id", "@prompt",
		"-t", "tag", "-vvv", "--check",
	}
	p := build(t, in)
	// Paths are never rewritten...
	if got := tail(p)[2:]; !reflect.DeepEqual(got, in.Args) {
		t.Errorf("args changed:\n%q\nwant\n%q", got, in.Args)
	}
	// ...only the ones outside the project root are mounted, read-only, at
	// their own path, in order of first use and once each.
	var ext []Mount
	for _, mt := range p.Mounts[1:] {
		ext = append(ext, mt)
	}
	wantExt := []Mount{
		{Host: "/etc/ans/outside.ini", Container: "/etc/ans/outside.ini", ReadOnly: true},
		{Host: "/home/u/vault.txt", Container: "/home/u/vault.txt", ReadOnly: true},
		{Host: "/home/u/key", Container: "/home/u/key", ReadOnly: true},
	}
	if !reflect.DeepEqual(ext, wantExt) {
		t.Errorf("ext mounts = %v, want %v", ext, wantExt)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "/nonexistent") {
		// -M lib:/nonexistent: the missing entry is a plain list entry,
		// left alone silently; nothing else may warn.
		if len(p.Warnings) != 0 {
			t.Errorf("warnings = %q", p.Warnings)
		}
	}
}

func TestArgRewritingEdgeCases(t *testing.T) {
	in := base()
	in.Exists = existsIn()
	in.Args = []string{
		"--private-key", "/missing/key", // outside, absent: warning
		"--vault-password-file=~/pw", // tilde: unchanged + warning
		"/abs/looks/like/path",       // stray absolute arg: warning
		"--tags=/odd",                // unknown flag with path-ish value: warning
		"-i",                         // dangling flag: kept
	}
	p := build(t, in)
	if got := tail(p)[1:]; !reflect.DeepEqual(got, in.Args) {
		t.Errorf("args changed: %q", got)
	}
	if len(p.Warnings) != 4 {
		t.Errorf("warnings = %q, want 4", p.Warnings)
	}
}

func TestDoubleDashStopsRewriting(t *testing.T) {
	in := base()
	in.Exists = existsIn("/x/key")
	in.Args = []string{"--", "--private-key", "/x/key"}
	p := build(t, in)
	if got := tail(p)[1:]; !reflect.DeepEqual(got, in.Args) {
		t.Errorf("args = %q", got)
	}
}

func TestOutsideMountDeduplicated(t *testing.T) {
	in := base()
	in.Exists = existsIn("/s/pw")
	in.Args = []string{"--vault-password-file", "/s/pw", "--become-password-file", "/s/pw"}
	p := build(t, in)
	n := 0
	for _, mt := range p.Mounts {
		if mt.Host == "/s/pw" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("mounted %d times", n)
	}
}

func TestPluginEventsAndSSH(t *testing.T) {
	in := base()
	in.PluginDir = "/cache/plugin-abc"
	in.EventDir = "/tmp/tgs-ev"
	in.EventFile = "events"
	in.SSHDir = "/home/u/.ssh"
	in.SSHAuthSock = "/tmp/ssh-x/agent.1"
	p := build(t, in)
	for _, v := range []string{
		"/cache/plugin-abc:/runner/plugin:ro",
		"/tmp/tgs-ev:/runner/events",
		"/home/u/.ssh:/runner/home/.ssh:ro",
		"/tmp/ssh-x/agent.1:/runner/ssh-agent.sock",
	} {
		if !hasPair(p.Argv, "-v", v) {
			t.Errorf("missing mount %s in %q", v, p.Argv)
		}
	}
	for _, e := range []string{
		"ANSIBLE_CALLBACK_PLUGINS=/runner/plugin",
		"TANGSIBLE_EVENT_FILE=/runner/events/events",
		"SSH_AUTH_SOCK=/runner/ssh-agent.sock",
	} {
		if !hasPair(p.Argv, "-e", e) {
			t.Errorf("missing env %s in %q", e, p.Argv)
		}
	}
}

func TestNetworkAndSELinux(t *testing.T) {
	cases := []struct {
		selinux  string
		wantOpt  bool
		rootSpec string
	}{
		{"", false, "/home/u/proj:/home/u/proj"},
		{"none", false, "/home/u/proj:/home/u/proj"},
		{"disable", true, "/home/u/proj:/home/u/proj"},
		{"z", false, "/home/u/proj:/home/u/proj:z"},
		{"Z", false, "/home/u/proj:/home/u/proj:Z"},
	}
	for _, c := range cases {
		in := base()
		in.Network = "host"
		in.SELinux = c.selinux
		p := build(t, in)
		if !strings.Contains(strings.Join(p.Argv, " "), "--network=host") {
			t.Errorf("%q: no --network=host", c.selinux)
		}
		if got := hasPair(p.Argv, "--security-opt", "label=disable"); got != c.wantOpt {
			t.Errorf("%q: label=disable = %v", c.selinux, got)
		}
		if !hasPair(p.Argv, "-v", c.rootSpec) {
			t.Errorf("%q: argv %q lacks %s", c.selinux, p.Argv, c.rootSpec)
		}
	}
	in := base()
	in.SELinux = "Z"
	in.ReadOnly = true
	if !hasPair(build(t, in).Argv, "-v", "/home/u/proj:/home/u/proj:ro,Z") {
		t.Error("ro,Z combination missing")
	}
}

func TestExtraMounts(t *testing.T) {
	in := base()
	in.Exists = existsIn("/data", "/cfg")
	in.ExtraMounts = []string{"/data:/data", "/cfg:/etc/cfg:ro"}
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/data:/data") || !hasPair(p.Argv, "-v", "/cfg:/etc/cfg:ro") {
		t.Errorf("argv = %q", p.Argv)
	}
}

func extraMountCase(t *testing.T, specs ...string) (*Plan, error) {
	t.Helper()
	in := base() // cwd /home/u/proj
	in.HomeDir = "/home/u"
	in.HostEnv = []string{"HOME=/home/u", "DATA=/srv/data"}
	in.Exists = existsIn("/data", "/cfg", "/srv/data", "/home/u/.aws", "/home/u/proj/local", "/etc/ssl/certs")
	in.ExtraMounts = specs
	return Build(in)
}

func TestExtraMountOptionsAndForms(t *testing.T) {
	cases := []struct {
		spec string
		want string // the -v value
	}{
		{"/data:/data", "/data:/data"},
		{"/data:/data:ro", "/data:/data:ro"},
		{"/data:/data:rw", "/data:/data"},
		{"/data:/data:ro,z", "/data:/data:ro,z"},
		{"/data:/data:z,ro", "/data:/data:ro,z"},
		{"/data:/data:Z", "/data:/data:Z"},
		{"/data:/data:O", "/data:/data:O"},
		{"/data:/data:ro,ro", "/data:/data:ro"},
		{" /data : /data : ro ", "/data:/data:ro"},
		{"/data:/data/", "/data:/data"},
		{"~/.aws:/runner/home/.aws:ro", "/home/u/.aws:/runner/home/.aws:ro"},
		{"$DATA:/data2", "/srv/data:/data2"},
		{"${DATA}:$DATA", "/srv/data:/srv/data"},
		{"local:/work", "/home/u/proj/local:/work"}, // relative source: from the working directory, not a named volume
		{"/data:~/mnt", "/data:/home/u/mnt"},
	}
	for _, c := range cases {
		p, err := extraMountCase(t, c.spec)
		if err != nil {
			t.Errorf("%q: %v", c.spec, err)
			continue
		}
		if !hasPair(p.Argv, "-v", c.want) {
			t.Errorf("%q: want -v %s in %q", c.spec, c.want, p.Argv)
		}
	}
}

func TestExtraMountErrors(t *testing.T) {
	cases := []struct {
		spec, want string
	}{
		{"/data", "want SOURCE:DESTINATION"},
		{"/data:/a:ro:extra", "want SOURCE:DESTINATION"},
		{":/a", "no source"},
		{"/data:", "no destination"},
		{"/missing:/a", "source /missing does not exist"},
		{"relative-missing:/a", "does not exist"},
		{"/data:relative", "must be an absolute path"},
		{"/data:/a:bogus", `unrecognized option "bogus" (allowed: O, Z, ro, rw, z)`},
		{"/data:/a:ro,rw", "ro and rw contradict"},
		{"/data:/a:z,Z", "z and Z contradict"},
		{"~other/x:/a", "cannot expand"},
		{"$UNDEFINED/x:/a", "does not exist"}, // left as written, so it is not a path that exists
	}
	for _, c := range cases {
		_, err := extraMountCase(t, c.spec)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err = %v, want it to contain %q", c.spec, err, c.want)
		} else if !strings.Contains(err.Error(), "extra_mounts entry") {
			t.Errorf("%q: the error should name the entry: %v", c.spec, err)
		}
	}
}

func TestExtraMountDestinations(t *testing.T) {
	// Two entries onto one destination: different sources are an error, the
	// same mount twice is just one.
	if _, err := extraMountCase(t, "/data:/x", "/cfg:/x"); err == nil || !strings.Contains(err.Error(), "already mounted at /x") {
		t.Errorf("same destination, different sources: %v", err)
	}
	p, err := extraMountCase(t, "/data:/x", "/data:/x")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, mt := range p.Mounts {
		if mt.Container == "/x" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a repeated entry produced %d mounts", n)
	}

	// Onto a destination tangsible itself uses: refused with a clear message...
	in := base()
	in.Exists = existsIn("/data")
	in.PluginDir = "/cache/plugin"
	in.ExtraMounts = []string{"/data:/runner/plugin"}
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "/runner/plugin, which tangsible already uses for /cache/plugin") {
		t.Errorf("collision with the plugin mount: %v", err)
	}
	in.ExtraMounts = []string{"/data:/home/u/proj"} // the project root's own path
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "already uses") {
		t.Errorf("collision with the project mount: %v", err)
	}
	// ...but the very same mount as an automatic one (known_hosts, which is
	// automatic now and was once configured by hand) is quietly one mount.
	in = base()
	in.SSHKnownHosts = "/home/u/.ssh/known_hosts"
	in.Exists = existsIn("/home/u/.ssh/known_hosts")
	in.ExtraMounts = []string{"/home/u/.ssh/known_hosts:/runner/home/.ssh/known_hosts"}
	p = build(t, in)
	n = 0
	for _, mt := range p.Mounts {
		if mt.Container == "/runner/home/.ssh/known_hosts" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("duplicate of an automatic mount: %d mounts", n)
	}
}

// An entry's own z/Z beats the engine-wide relabel mode.
func TestExtraMountRelabelOptionVersusSELinuxMode(t *testing.T) {
	in := base()
	in.Exists = existsIn("/data", "/cfg")
	in.SELinux = "Z"
	in.ExtraMounts = []string{"/data:/d", "/cfg:/c:ro,z"}
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/data:/d:Z") {
		t.Errorf("a plain entry gets the mode: %q", p.Argv)
	}
	if !hasPair(p.Argv, "-v", "/cfg:/c:ro,z") {
		t.Errorf("an entry with its own z keeps it, without a second label: %q", p.Argv)
	}
}

func TestCheckExtraMounts(t *testing.T) {
	dir := t.TempDir()
	if err := CheckExtraMounts([]string{dir + ":/x:ro"}, "/", "/home/u", nil, nil); err != nil {
		t.Errorf("an existing source (real os.Stat): %v", err)
	}
	if err := CheckExtraMounts([]string{dir + "/nope:/x"}, "/", "/home/u", nil, nil); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing source: %v", err)
	}
	if err := CheckExtraMounts(nil, "/", "", nil, nil); err != nil {
		t.Errorf("nothing configured: %v", err)
	}
}

func TestEnvForwarding(t *testing.T) {
	in := base()
	in.HostEnv = []string{
		"ANSIBLE_HOST_KEY_CHECKING=False",
		"ANSIBLE_CONFIG=/home/u/ansible.cfg",
		"ANSIBLE_ROLES_PATH=/home/u/roles",
		"ANSIBLE_CALLBACK_PLUGINS=/host/plugins",
		"ANSIBLE_INVENTORY=/home/u/inv",
		"ANSIBLE_INVENTORY_UNPARSED_WARNING=false",
		"ANSIBLE_FORCE_COLOR=0",
		"ANSIBLE_REMOTE_TEMP=/tmp/.ansible",
		"HTTPS_PROXY=http://proxy:3128",
		"NO_COLOR=1",
		"HOME=/home/u",
		"SECRET=nope",
	}
	in.ExtraEnv = []string{"ANSIBLE_FORCE_COLOR=1", "ANSIBLE_JSON_INDENT=0"}
	in.PluginDir = "/cache/p"
	p := build(t, in)
	wantEnv := []string{
		"ANSIBLE_FORCE_COLOR=1", "ANSIBLE_HOST_KEY_CHECKING=False",
		"ANSIBLE_INVENTORY_UNPARSED_WARNING=false", "ANSIBLE_JSON_INDENT=0", "ANSIBLE_REMOTE_TEMP=/tmp/.ansible",
		"HTTPS_PROXY=http://proxy:3128", "NO_COLOR=1",
	}
	if !reflect.DeepEqual(p.Env, wantEnv) {
		t.Errorf("env = %q\nwant  %q", p.Env, wantEnv)
	}
	wantDropped := []string{"ANSIBLE_CONFIG", "ANSIBLE_INVENTORY", "ANSIBLE_ROLES_PATH"}
	if !reflect.DeepEqual(p.Dropped, wantDropped) {
		t.Errorf("dropped = %q, want %q", p.Dropped, wantDropped)
	}
	// Values must never reach the command line: only bare names.
	joined := strings.Join(p.Argv, "\x00")
	if strings.Contains(joined, "proxy:3128") || strings.Contains(joined, "False") {
		t.Errorf("a forwarded value leaked into argv: %q", p.Argv)
	}
	if !hasPair(p.Argv, "-e", "HTTPS_PROXY") {
		t.Errorf("no bare -e HTTPS_PROXY in %q", p.Argv)
	}
	// The fixed plugin path wins over the host's dropped one.
	if !hasPair(p.Argv, "-e", "ANSIBLE_CALLBACK_PLUGINS=/runner/plugin") {
		t.Errorf("plugin env missing: %q", p.Argv)
	}
}

func TestResolveSELinux(t *testing.T) {
	cases := []struct {
		setting   string
		enforcing bool
		want      string
	}{
		{"", true, "disable"}, {"", false, "none"},
		{"Z", false, "Z"}, {"none", true, "none"},
	}
	for _, c := range cases {
		if got := ResolveSELinux(c.setting, c.enforcing); got != c.want {
			t.Errorf("ResolveSELinux(%q,%v) = %q, want %q", c.setting, c.enforcing, got, c.want)
		}
	}
}

func TestShortImageName(t *testing.T) {
	for in, want := range map[string]string{
		"ghcr.io/ansible-community/community-ee-base:latest":  "community-ee-base:latest",
		"quay.io/ansible/ee-minimal":                          "ee-minimal",
		"localhost:5000/team/ee:2":                            "ee:2",
		"ee:1":                                                "ee:1",
		"reg.io/a/ee@sha256:0123456789abcdef0123456789abcdef": "ee@sha256:0123456789ab",
	} {
		if got := ShortImageName(in); got != want {
			t.Errorf("ShortImageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSSHKnownHostsMount(t *testing.T) {
	in := base()
	in.SSHKnownHosts = "/home/u/.ssh/known_hosts"
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/.ssh/known_hosts:/runner/home/.ssh/known_hosts:ro") {
		t.Errorf("known_hosts not mounted read-only: %q", p.Argv)
	}
	// The whole directory already carries it: no nested second mount.
	in.SSHDir = "/home/u/.ssh"
	p = build(t, in)
	for _, mt := range p.Mounts {
		if mt.Container == "/runner/home/.ssh/known_hosts" {
			t.Errorf("known_hosts mounted on top of the ssh dir: %v", p.Mounts)
		}
	}
}

// Under the relabel modes the agent socket is neither mounted nor relabeled:
// a confined container can't reach it anyway.
func TestSSHAgentSkippedUnderRelabelModes(t *testing.T) {
	for _, mode := range []string{"z", "Z"} {
		in := base()
		in.SELinux = mode
		in.SSHAuthSock = "/tmp/ssh-x/agent.1"
		p := build(t, in)
		if strings.Contains(strings.Join(p.Argv, " "), "agent.1") || strings.Contains(strings.Join(p.Argv, " "), "SSH_AUTH_SOCK") {
			t.Errorf("%s: agent socket still passed: %q", mode, p.Argv)
		}
		if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "SSH agent is not forwarded") {
			t.Errorf("%s: warnings = %q", mode, p.Warnings)
		}
	}
	for _, mode := range []string{"", "none", "disable"} {
		in := base()
		in.SELinux = mode
		in.SSHAuthSock = "/tmp/ssh-x/agent.1"
		p := build(t, in)
		if !hasPair(p.Argv, "-v", "/tmp/ssh-x/agent.1:/runner/ssh-agent.sock") || len(p.Warnings) != 0 {
			t.Errorf("%q: agent should be forwarded silently: %q %q", mode, p.Argv, p.Warnings)
		}
	}
}

func TestHostSearch(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"search (macOS)", "search example.com\nnameserver 192.168.1.1\n", []string{"example.com"}},
		{"several search domains", "search example.com corp.example\n", []string{"example.com", "corp.example"}},
		{"the last search line counts", "search old.example\nsearch example.com\n", []string{"example.com"}},
		{"search wins over domain", "domain other.example\nsearch example.com\n", []string{"example.com"}},
		{"domain only", "domain example.com\n", []string{"example.com"}},
		{"flag-shaped values are dropped", "search --privileged example.com\n", []string{"example.com"}},
		{"comments", "# search nope.example\n", nil},
		{"empty file", "", nil},
	}
	for _, c := range cases {
		if got := HostSearch(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: HostSearch(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestDomainOnlySearch(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"domain only (the dropped case)", "domain example.com\nnameserver 127.0.0.1\n", []string{"example.com"}},
		{"search is left to the engine", "search example.com corp.example\nnameserver 10.0.0.1\n", nil},
		{"search wins when both exist", "domain example.com\nsearch other.example\n", nil},
		{"search wins even when it comes first", "search other.example\ndomain example.com\n", nil},
		{"neither directive", "nameserver 127.0.0.53\noptions edns0\n", nil},
		{"the last domain counts", "domain first.example\ndomain example.com\n", []string{"example.com"}},
		{"comments and blank lines", "# domain nope.example\n; domain nope2.example\n\n  domain  example.com  \n", []string{"example.com"}},
		{"tabs", "domain\texample.com\n", []string{"example.com"}},
		{"domain without a value", "domain\nnameserver 1.1.1.1\n", nil},
		{"a flag-shaped value is ignored", "domain --privileged\n", nil},
		{"a value with a space-separated extra is cut to the first word", "domain example.com extra\n", []string{"example.com"}},
		{"empty file", "", nil},
	}
	for _, c := range cases {
		if got := DomainOnlySearch(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: DomainOnlySearch(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

func TestDNSSearchFlags(t *testing.T) {
	in := base()
	if joined := strings.Join(build(t, in).Argv, " "); strings.Contains(joined, "--dns-search") {
		t.Errorf("no search domain given, yet: %q", joined)
	}
	in.DNSSearch = []string{"example.com", "corp.example"}
	argv := build(t, in).Argv
	for _, want := range []string{"--dns-search=example.com", "--dns-search=corp.example"} {
		found := false
		for _, a := range argv {
			if a == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s in %q", want, argv)
		}
	}
	// With the host network as well: the engine drops "domain" there too.
	in.Network = "host"
	if !strings.Contains(strings.Join(build(t, in).Argv, " "), "--network=host --dns-search=example.com") {
		t.Errorf("host network: %q", build(t, in).Argv)
	}
}

func TestSystemKnownHostsMount(t *testing.T) {
	in := base()
	if joined := strings.Join(build(t, in).Argv, " "); strings.Contains(joined, "ssh_known_hosts") {
		t.Errorf("nothing given, yet: %q", joined)
	}
	in.SSHSystemKnownHosts = "/etc/ssh/ssh_known_hosts"
	if !hasPair(build(t, in).Argv, "-v", "/etc/ssh/ssh_known_hosts:/etc/ssh/ssh_known_hosts:ro") {
		t.Errorf("not mounted read-only at its own path: %q", build(t, in).Argv)
	}
	// It is a separate file from the user's: mounted whether or not the whole
	// ssh dir is, and alongside the user's known_hosts.
	in.SSHDir = "/home/u/.ssh"
	in.SSHKnownHosts = "/home/u/.ssh/known_hosts"
	if !hasPair(build(t, in).Argv, "-v", "/etc/ssh/ssh_known_hosts:/etc/ssh/ssh_known_hosts:ro") {
		t.Errorf("with ssh_dir: %q", build(t, in).Argv)
	}
}

// Under :z/:Z the engine would relabel a file in /etc, so it is left out
// (with a warning) instead.
func TestSystemKnownHostsSkippedUnderRelabelModes(t *testing.T) {
	for _, mode := range []string{"z", "Z"} {
		in := base()
		in.SELinux = mode
		in.SSHSystemKnownHosts = "/etc/ssh/ssh_known_hosts"
		p := build(t, in)
		if strings.Contains(strings.Join(p.Argv, " "), "/etc/ssh/ssh_known_hosts") {
			t.Errorf("%s: still mounted: %q", mode, p.Argv)
		}
		if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "system-wide /etc/ssh/ssh_known_hosts is not mounted") {
			t.Errorf("%s: warnings = %q", mode, p.Warnings)
		}
	}
	for _, mode := range []string{"", "none", "disable"} {
		in := base()
		in.SELinux = mode
		in.SSHSystemKnownHosts = "/etc/ssh/ssh_known_hosts"
		p := build(t, in)
		if !hasPair(p.Argv, "-v", "/etc/ssh/ssh_known_hosts:/etc/ssh/ssh_known_hosts:ro") || len(p.Warnings) != 0 {
			t.Errorf("%q: should be mounted silently: %q %q", mode, p.Argv, p.Warnings)
		}
	}
}

func dirsIn(paths ...string) func(string) bool { return existsIn(paths...) }

func mountHosts(p *Plan) []string {
	var hosts []string
	for _, mt := range p.Mounts[1:] { // [0] is the project root
		hosts = append(hosts, mt.Host)
	}
	return hosts
}

// Ansible reads group_vars/host_vars from the inventory file's directory, so
// an inventory file outside the project brings those two directories along -
// and nothing else from its directory.
func TestInventoryFileMountsItsGroupAndHostVars(t *testing.T) {
	in := base()
	in.Exists = existsIn("/srv/inv/hosts.ini", "/srv/inv/group_vars", "/srv/inv/host_vars", "/srv/inv/secrets")
	in.IsDir = dirsIn("/srv/inv/group_vars", "/srv/inv/host_vars", "/srv/inv/secrets")
	in.Args = []string{"-i", "/srv/inv/hosts.ini"}
	p := build(t, in)
	want := []string{"/srv/inv/hosts.ini", "/srv/inv/group_vars", "/srv/inv/host_vars"}
	if got := mountHosts(p); !reflect.DeepEqual(got, want) {
		t.Errorf("mounts = %q, want %q", got, want)
	}
	for _, mt := range p.Mounts[1:] {
		if !mt.ReadOnly || mt.Host != mt.Container {
			t.Errorf("%+v: want read-only at its own path", mt)
		}
	}
	for _, flag := range []string{"--inventory", "--inventory-file"} {
		in.Args = []string{flag, "/srv/inv/hosts.ini"}
		if got := mountHosts(build(t, in)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: mounts = %q", flag, got)
		}
	}
	in.Args = []string{"--inventory=/srv/inv/hosts.ini"}
	if got := mountHosts(build(t, in)); !reflect.DeepEqual(got, want) {
		t.Errorf("--inventory=: mounts = %q", got)
	}
}

func TestInventoryCompanionsOnlyWhenTheyExist(t *testing.T) {
	in := base()
	in.Exists = existsIn("/srv/inv/hosts.ini", "/srv/inv/host_vars")
	in.IsDir = dirsIn("/srv/inv/host_vars")
	in.Args = []string{"-i", "/srv/inv/hosts.ini"}
	if got, want := mountHosts(build(t, in)), []string{"/srv/inv/hosts.ini", "/srv/inv/host_vars"}; !reflect.DeepEqual(got, want) {
		t.Errorf("mounts = %q, want %q", got, want)
	}
	// A file named group_vars is not the directory Ansible reads.
	in.Exists = existsIn("/srv/inv/hosts.ini", "/srv/inv/group_vars")
	in.IsDir = dirsIn()
	if got, want := mountHosts(build(t, in)), []string{"/srv/inv/hosts.ini"}; !reflect.DeepEqual(got, want) {
		t.Errorf("group_vars as a file: mounts = %q, want %q", got, want)
	}
}

// An inventory directory is mounted whole (companions included); one inside
// the project is already covered; a host list is not a path.
func TestInventoryCompanionsNotAddedWhereTheyAreAlreadyThere(t *testing.T) {
	in := base()
	in.Exists = existsIn("/srv/inv", "/srv/inv/group_vars", "/home/u/proj/inv/hosts", "/home/u/proj/inv/group_vars")
	in.IsDir = dirsIn("/srv/inv", "/srv/inv/group_vars", "/home/u/proj/inv/group_vars")
	in.Args = []string{"-i", "/srv/inv"}
	if got, want := mountHosts(build(t, in)), []string{"/srv/inv"}; !reflect.DeepEqual(got, want) {
		t.Errorf("inventory directory: mounts = %q, want %q", got, want)
	}
	in.Args = []string{"-i", "inv/hosts"}
	if got := mountHosts(build(t, in)); len(got) != 0 {
		t.Errorf("inventory inside the project: extra mounts %q", got)
	}
	in.Args = []string{"-i", "web1,web2,"}
	if got := mountHosts(build(t, in)); len(got) != 0 {
		t.Errorf("host list: extra mounts %q", got)
	}
}

func TestInventoryCompanionsListAndDedupe(t *testing.T) {
	in := base()
	in.Exists = existsIn("/srv/inv/a.ini", "/srv/inv/b.ini", "/srv/inv/group_vars", "/other/c.ini", "/other/host_vars")
	in.IsDir = dirsIn("/srv/inv/group_vars", "/other/host_vars")
	// One value with several entries, and a second -i: two files in the same
	// directory share their companions.
	in.Args = []string{"-i", "/srv/inv/a.ini,localhost,/other/c.ini", "-i", "/srv/inv/b.ini"}
	want := []string{"/srv/inv/a.ini", "/srv/inv/group_vars", "/other/c.ini", "/other/host_vars", "/srv/inv/b.ini"}
	if got := mountHosts(build(t, in)); !reflect.DeepEqual(got, want) {
		t.Errorf("mounts = %q, want %q", got, want)
	}
}

func TestInventoryTildeIsNotGuessed(t *testing.T) {
	in := base()
	in.Args = []string{"-i", "~/inv/hosts.ini"}
	p := build(t, in)
	if got := mountHosts(p); len(got) != 0 {
		t.Errorf("a ~ path produced mounts: %q", got)
	}
}

func TestExpandPath(t *testing.T) {
	env := map[string]string{"HOME": "/home/u", "DIR": "/srv/x", "REL": "rel"}
	cases := []struct {
		in, home, want string
	}{
		{"~/k", "/home/u", "/home/u/k"},
		{"~", "/home/u", "/home/u"},
		{"~/k", "", "~/k"}, // no home known: left for the caller to warn about
		{"~other/k", "/home/u", "~other/k"},
		{"a~/b", "/home/u", "a~/b"},
		{"$HOME/k", "", "/home/u/k"},
		{"${DIR}/k", "", "/srv/x/k"},
		{"$DIR/$REL", "", "/srv/x/rel"},
		{"$UNDEFINED/k", "", "$UNDEFINED/k"},
		{"${UNDEFINED}/k", "", "${UNDEFINED}/k"},
		{"/plain/path", "/home/u", "/plain/path"},
		{"", "/home/u", ""},
		{"$", "", "$"},
	}
	for _, c := range cases {
		if got := expandPath(c.in, c.home, env); got != c.want {
			t.Errorf("expandPath(%q, %q) = %q, want %q", c.in, c.home, got, c.want)
		}
	}
	// Variables first, then the tilde, as Ansible does: a variable whose value
	// starts with ~ is expanded too.
	if got := expandPath("$T/x", "/home/u", map[string]string{"T": "~/t"}); got != "/home/u/t/x" {
		t.Errorf("variable holding a ~ path: %q", got)
	}
}

// A ~ in a path option means the host user's home; inside the container it
// would be the container's, so it is expanded first and the result mounted.
func TestTildeAndVariablesInPathOptions(t *testing.T) {
	in := base()
	in.HomeDir = "/home/u"
	in.HostEnv = []string{"DATA=/srv/data", "HOME=/home/u"}
	in.Playbook = "site.yml"
	in.Exists = existsIn(
		"/home/u/pw", "/home/u/k", "/home/u/vars.yml", "/home/u/lib", "/home/u/lib2",
		"/home/u/vault-pw", "/home/u/inv/hosts.ini", "/home/u/inv/group_vars", "/srv/data/extra.yml",
	)
	in.IsDir = dirsIn("/home/u/inv/group_vars")
	in.Args = []string{
		"--vault-password-file=~/pw",
		"--private-key", "~/k",
		"-e", "@~/vars.yml",
		"-e@$DATA/extra.yml",
		"-M", "~/lib:${HOME}/lib2:/nonexistent",
		"--vault-id", "dev@~/vault-pw",
		"-i", "~/inv/hosts.ini",
		"-e", "k=~/not-a-file", // a plain variable assignment, not a path
		"-t", "~tag",
	}
	p := build(t, in)
	want := []string{
		"--vault-password-file=/home/u/pw",
		"--private-key", "/home/u/k",
		"-e", "@/home/u/vars.yml",
		"-e@/srv/data/extra.yml",
		"-M", "/home/u/lib:/home/u/lib2:/nonexistent",
		"--vault-id", "dev@/home/u/vault-pw",
		"-i", "/home/u/inv/hosts.ini",
		"-e", "k=~/not-a-file",
		"-t", "~tag",
	}
	if got := tail(p)[2:]; !reflect.DeepEqual(got, want) {
		t.Errorf("args =\n%q\nwant\n%q", got, want)
	}
	have := map[string]bool{}
	for _, mt := range p.Mounts {
		have[mt.Host] = mt.ReadOnly
	}
	for _, path := range []string{"/home/u/pw", "/home/u/k", "/home/u/vars.yml", "/srv/data/extra.yml", "/home/u/lib", "/home/u/lib2", "/home/u/vault-pw", "/home/u/inv/hosts.ini", "/home/u/inv/group_vars"} {
		if ro, ok := have[path]; !ok || !ro {
			t.Errorf("%s: not mounted read-only (mounts: %v)", path, p.Mounts)
		}
	}
	if len(p.Warnings) != 0 {
		t.Errorf("warnings = %q", p.Warnings)
	}
}

func TestTildeUserAndMissingHomeStayWarned(t *testing.T) {
	// ~other has no home we know of.
	in := base()
	in.HomeDir = "/home/u"
	in.Args = []string{"--private-key", "~other/k"}
	p := build(t, in)
	if got := tail(p)[1:]; !reflect.DeepEqual(got, []string{"--private-key", "~other/k"}) || len(p.Warnings) != 1 {
		t.Errorf("~user: args %q, warnings %q", got, p.Warnings)
	}
	// No home given at all (cannot happen from the runner, but the builder must not guess).
	in = base()
	in.Args = []string{"--private-key", "~/k"}
	p = build(t, in)
	if got := tail(p)[1:]; !reflect.DeepEqual(got, []string{"--private-key", "~/k"}) || len(p.Warnings) != 1 {
		t.Errorf("no home: args %q, warnings %q", got, p.Warnings)
	}
}

func TestTildeInPlaybookArgument(t *testing.T) {
	in := base() // cwd /home/u/proj
	in.HomeDir = "/home/u"
	in.Playbook = "~/proj/site.yml"
	p := build(t, in)
	if got := tail(p)[1]; got != "/home/u/proj/site.yml" {
		t.Errorf("playbook argument = %q", got)
	}
	if p.Mounts[0].Host != "/home/u/proj" {
		t.Errorf("project root = %q", p.Mounts[0].Host)
	}
}

// A path that doesn't exist after expansion is reported with the expanded
// (host) path, which is what the user can act on.
func TestExpandedPathThatDoesNotExistWarns(t *testing.T) {
	in := base()
	in.HomeDir = "/home/u"
	in.Args = []string{"--vault-password-file", "~/missing"}
	p := build(t, in)
	if got := tail(p)[1:]; !reflect.DeepEqual(got, []string{"--vault-password-file", "/home/u/missing"}) {
		t.Errorf("args = %q", got)
	}
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "/home/u/missing does not exist") {
		t.Errorf("warnings = %q", p.Warnings)
	}
}

func envOf(p *Plan) map[string]string {
	m := map[string]string{}
	for _, kv := range p.Env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

func TestPassEnv(t *testing.T) {
	in := base()
	in.HostEnv = []string{
		"AWS_PROFILE=prod", "AWS_REGION=eu-west-1", "AWS_SECRET_ACCESS_KEY=s3cr3t-value",
		"KUBECONFIG=/home/u/.kube/config", "OTHER=nope", "AWSX=prefix-needs-the-underscore",
	}
	in.PassEnv = []string{"AWS_*", "KUBECONFIG", "NOT_SET_ANYWHERE"}
	p := build(t, in)
	got := envOf(p)
	want := map[string]string{
		"AWS_PROFILE": "prod", "AWS_REGION": "eu-west-1", "AWS_SECRET_ACCESS_KEY": "s3cr3t-value",
		"KUBECONFIG": "/home/u/.kube/config",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("env = %v, want %v", got, want)
	}
	// The values travel in the engine process's own environment, never as arguments.
	joined := strings.Join(p.Argv, "\x00")
	for _, secret := range []string{"s3cr3t-value", "prod", "/home/u/.kube/config"} {
		if strings.Contains(joined, secret) {
			t.Errorf("a passed value leaked into argv: %q", secret)
		}
	}
	for _, name := range []string{"AWS_PROFILE", "AWS_SECRET_ACCESS_KEY", "KUBECONFIG"} {
		if !hasPair(p.Argv, "-e", name) {
			t.Errorf("no bare -e %s in %q", name, p.Argv)
		}
	}
}

func TestSetEnv(t *testing.T) {
	in := base()
	in.HostEnv = []string{"ANSIBLE_FORKS=3"}
	in.SetEnv = map[string]string{"LANG": "C.UTF-8", "ANSIBLE_FORKS": "20", "EMPTY": ""}
	got := envOf(build(t, in))
	// A set value beats a forwarded host value; an empty one is still set.
	want := map[string]string{"LANG": "C.UTF-8", "ANSIBLE_FORKS": "20", "EMPTY": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("env = %v, want %v", got, want)
	}
}

// What was asked for beats the automatic filter, but never what tangsible
// itself needs.
func TestUserEnvPrecedence(t *testing.T) {
	in := base()
	in.PluginDir = "/cache/plugin"
	in.HostEnv = []string{"ANSIBLE_CONFIG=/home/u/ansible.cfg", "ANSIBLE_ROLES_PATH=/home/u/roles", "HOME=/home/u"}
	in.ExtraEnv = []string{"ANSIBLE_JSON_INDENT=0"}
	in.PassEnv = []string{"ANSIBLE_CONFIG", "HOME"}
	in.SetEnv = map[string]string{"ANSIBLE_JSON_INDENT": "4", "SSH_AUTH_SOCK": "/evil", "ANSIBLE_CALLBACK_PLUGINS": "/evil"}
	p := build(t, in)
	got := envOf(p)
	if got["ANSIBLE_CONFIG"] != "/home/u/ansible.cfg" {
		t.Errorf("an explicitly passed path-like variable was dropped: %v", got)
	}
	if !reflect.DeepEqual(p.Dropped, []string{"ANSIBLE_ROLES_PATH"}) {
		t.Errorf("dropped = %q, want only the one nobody asked for", p.Dropped)
	}
	if got["ANSIBLE_JSON_INDENT"] != "0" {
		t.Errorf("tangsible's own ExtraEnv must win over set_env: %v", got)
	}
	for _, name := range []string{"HOME", "SSH_AUTH_SOCK", "ANSIBLE_CALLBACK_PLUGINS"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s was forwarded although tangsible sets it itself: %v", name, got)
		}
	}
	if !hasPair(p.Argv, "-e", "ANSIBLE_CALLBACK_PLUGINS=/runner/plugin") || !hasPair(p.Argv, "-e", "HOME=/runner/home") {
		t.Errorf("tangsible's own values are missing: %q", p.Argv)
	}
}

func TestCheckEnv(t *testing.T) {
	host := []string{"AWS_PROFILE=p", "KUBECONFIG=/k"}
	ok := func(pass []string, set map[string]string) []string {
		t.Helper()
		w, err := CheckEnv(pass, set, host)
		if err != nil {
			t.Fatalf("CheckEnv(%q, %v): %v", pass, set, err)
		}
		return w
	}
	if w := ok([]string{"AWS_*", "KUBECONFIG"}, map[string]string{"LANG": "C"}); len(w) != 0 {
		t.Errorf("clean config warned: %q", w)
	}
	w := ok([]string{"NOT_SET", "GOOGLE_*"}, nil)
	if len(w) != 2 || !strings.Contains(w[0], "NOT_SET is not set") || !strings.Contains(w[1], `"GOOGLE_*" matches no variable`) {
		t.Errorf("warnings = %q", w)
	}

	bad := []struct {
		pass []string
		set  map[string]string
		want []string
	}{
		{[]string{"*"}, nil, []string{"whole environment"}},
		{[]string{"1BAD"}, nil, []string{`pass_env entry "1BAD"`, "not a valid variable name"}},
		{[]string{"A B"}, nil, []string{"not a valid variable name"}},
		{[]string{"A=B"}, nil, []string{"not a valid variable name"}},
		{[]string{"HOME"}, nil, []string{`pass_env entry "HOME": tangsible sets this variable itself`}},
		{nil, map[string]string{"SSH_AUTH_SOCK": "x"}, []string{`set_env entry "SSH_AUTH_SOCK": tangsible sets this variable itself`}},
		{nil, map[string]string{"has space": "x"}, []string{`set_env entry "has space"`}},
		{[]string{"HOME", "9"}, map[string]string{"TANGSIBLE_EVENT_FILE": "x"}, []string{"HOME", "9", "TANGSIBLE_EVENT_FILE"}}, // every problem at once
	}
	for _, c := range bad {
		_, err := CheckEnv(c.pass, c.set, host)
		if err == nil {
			t.Errorf("CheckEnv(%q, %v): want an error", c.pass, c.set)
			continue
		}
		for _, part := range c.want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("CheckEnv(%q, %v): %q lacks %q", c.pass, c.set, err, part)
			}
		}
	}
	// A prefix that merely begins like a reserved name is fine.
	if _, err := CheckEnv([]string{"HOME_*", "ANSIBLE_*"}, nil, host); err != nil {
		t.Errorf("a prefix is not a reserved name: %v", err)
	}
}

func TestBroadRoot(t *testing.T) {
	for _, c := range []struct {
		root, home string
		warn       bool
	}{
		{"/home/u/proj", "/home/u", false},
		{"/home/u", "/home/u", true},
		{"/home/u/", "/home/u", true},
		{"/home", "/home/u", true},
		{"/home", "", true},
		{"/srv/ansible", "/home/u", false},
		{"/home/u/proj", "", false},
		{"/home/ux", "/home/u", false},
	} {
		if got := broadRoot(c.root, c.home) != ""; got != c.warn {
			t.Errorf("broadRoot(%q, %q) warns = %v, want %v", c.root, c.home, got, c.warn)
		}
	}
}

func TestHomeAsProjectWarns(t *testing.T) {
	in := base()
	in.HomeDir = "/home/u"
	if w := build(t, in).Warnings; len(w) != 0 {
		t.Errorf("an ordinary project should not warn: %v", w)
	}
	in.Cwd = "/home/u"
	w := build(t, in).Warnings
	if len(w) != 1 || !strings.Contains(w[0], "your home directory") {
		t.Errorf("running from $HOME should warn once: %v", w)
	}
}

func TestRunAsRoot(t *testing.T) {
	in := base()
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	in.RunAsRoot = true
	in.SSHDir = "/home/u/.ssh"
	p := build(t, in)
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--user=root",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-v", "/home/u/.ssh:/root/.ssh:ro",
		"-e", "HOME=/root", "img:1", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
	for _, a := range p.Argv {
		if strings.Contains(a, "keep-id") || strings.Contains(a, "passwd-entry") || strings.Contains(a, "/runner/home") {
			t.Errorf("host-user flag %q in a root run", a)
		}
	}
}

func TestRunAsRootKnownHosts(t *testing.T) {
	in := base()
	in.RunAsRoot = true
	in.SSHKnownHosts = "/home/u/.ssh/known_hosts"
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/.ssh/known_hosts:/root/.ssh/known_hosts:ro") {
		t.Errorf("argv = %q", p.Argv)
	}
}

func TestBecomeFailure(t *testing.T) {
	for _, s := range []string{
		"fatal: [localhost]: FAILED! => {\"msg\": \"Task failed: Duplicate become password prompt encountered waiting for become success.\"}",
		`"msg": "Task failed: Premature end of stream waiting for become success.\n>>> Standard Error\nsudo: a password is required"`,
	} {
		if !BecomeFailure(s) {
			t.Errorf("not recognized: %q", s)
		}
	}
	for _, s := range []string{"", "sudo: a password is required", "Premature end of stream waiting for become success", "TASK [Install sudo]"} {
		if BecomeFailure(s) {
			t.Errorf("false positive: %q", s)
		}
	}
}

func TestLauncherMode(t *testing.T) {
	in := base()
	in.Playbook = "site.yml"
	in.Args = []string{"-i", "inv"}
	in.EventDir = "/tmp/tgs-ee-1"
	in.EventFile = "events"
	in.LauncherFile = "/tmp/tgs-ee-1/launcher.py"
	in.HookCmdFile, in.HookEventFile = "hook-cmd", "hook-events"
	p := build(t, in)

	var found bool
	for _, m := range p.Mounts {
		if m.Host == in.LauncherFile && m.Container == ContainerLauncher && m.ReadOnly {
			found = true
		}
	}
	if !found {
		t.Errorf("launcher not mounted read-only: %+v", p.Mounts)
	}
	if !hasPair(p.Argv, "-e", "TANGSIBLE_HOOK_PATHS=/runner/events/hook-cmd,/runner/events/hook-events") {
		t.Errorf("hook paths not set: %v", p.Argv)
	}
	n := len(p.Argv)
	want := []string{"img:1", "sh", "-c", LauncherShell(ContainerLauncher), "sh", "site.yml", "-i", "inv"}
	if got := p.Argv[n-len(want):]; !reflect.DeepEqual(got, want) {
		t.Errorf("tail = %q, want %q", got, want)
	}
	for _, a := range p.Argv {
		if a == "ansible-playbook" {
			t.Errorf("ansible-playbook run directly in launcher mode: %v", p.Argv)
		}
	}
}

func TestLauncherModeNeedsChannels(t *testing.T) {
	in := base()
	in.Playbook = "site.yml"
	in.LauncherFile = "/tmp/l.py"
	if _, err := Build(in); err == nil || !strings.Contains(err.Error(), "launcher mode") {
		t.Errorf("err = %v", err)
	}
}

// Docker (rootless): the container runs as root - the host user there - with
// no passwd entry or keep-id, a root home, and the host user's name for ssh.
func TestBuildDocker(t *testing.T) {
	in := base()
	in.Engine = "docker"
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	in.HostEnv = []string{"USER=klaus", "LOGNAME=klaus"}
	p := build(t, in)
	if p.Engine != "docker" {
		t.Errorf("engine = %q", p.Engine)
	}
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--user=root",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-e", "HOME=/root", "-e", "USER=klaus", "-e", "LOGNAME=klaus",
		"img:1", "sh", "-c", passwdShell, "klaus", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
	for _, a := range p.Argv {
		if strings.HasPrefix(a, "--userns") || strings.HasPrefix(a, "--passwd-entry") || a == "--tmpfs" {
			t.Errorf("podman-only flag %q in a docker command", a)
		}
	}
	// ~/.ssh goes to root's home.
	in.SSHDir = "/home/u/.ssh"
	p = build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/.ssh:/root/.ssh:ro") {
		t.Errorf("ssh dir not in /root: %q", p.Argv)
	}
	// No USER in the host environment, or one that is no safe name: nothing
	// is invented, and the command is not wrapped.
	for _, env := range [][]string{nil, {"USER=a:b"}, {"USER=-x"}, {"USER=a b"}} {
		in.HostEnv = env
		p := build(t, in)
		for _, a := range p.Argv {
			if strings.HasPrefix(a, "USER=") || a == passwdShell {
				t.Errorf("env %q: %q in the command", env, a)
			}
		}
	}
	// Launcher mode: the wrapper comes first, the launcher shell stays whole.
	in.HostEnv = []string{"USER=klaus"}
	in.LauncherFile, in.EventDir, in.HookCmdFile, in.HookEventFile = "/x/launcher.py", "/x/ev", "c", "e"
	argv := build(t, in).Argv
	i := slices.Index(argv, "img:1")
	if got := argv[i+1 : i+5]; !reflect.DeepEqual(got, []string{"sh", "-c", passwdShell, "klaus"}) ||
		argv[i+5] != "sh" || argv[i+6] != "-c" || argv[i+7] != LauncherShell(ContainerLauncher) {
		t.Errorf("launcher argv after the image: %q", argv[i+1:])
	}
}

// Apple's container: root with the host user's name, the agent forwarded by
// --ssh instead of a mounted socket, --rosetta when the image needs it, no
// podman flags.
func TestBuildAppleContainer(t *testing.T) {
	in := base()
	in.Engine = "container"
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	in.HostEnv = []string{"USER=klaus", "LOGNAME=klaus", "SSH_AUTH_SOCK=/tmp/agent.sock"}
	in.SSHAuthSock = "/tmp/agent.sock"
	in.Rosetta = true
	p := build(t, in)
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--user=root", "--ssh", "--rosetta", "--progress", "none",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-e", "HOME=/root", "-e", "USER=klaus", "-e", "LOGNAME=klaus",
		"img:1", "sh", "-c", passwdShell, "klaus", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
	for _, e := range p.Env {
		if strings.HasPrefix(e, "SSH_AUTH_SOCK=") {
			t.Errorf("the host's agent socket is passed: %q", e)
		}
	}
	// mac_container_wait_for_ipv6: the wait comes first, then the user's
	// wrapper.
	in.WaitForIPv6 = true
	wantV6 := []string{"img:1", "sh", "-c", waitIPv6Shell, "sh", "sh", "-c", passwdShell, "klaus", "ansible-playbook", "site.yml"}
	if got := build(t, in); !reflect.DeepEqual(got.Argv[len(got.Argv)-len(wantV6):], wantV6) || len(got.Warnings) != 0 {
		t.Errorf("argv = %q\nwant tail %q (warnings %q)", got.Argv, wantV6, got.Warnings)
	}
	// Other engines ignore it silently: one config file serves a Mac and a
	// Linux host.
	for _, engine := range []string{"podman", "docker"} {
		in.Engine = engine
		p := build(t, in)
		if slices.Contains(p.Argv, waitIPv6Shell) || len(p.Warnings) != 0 {
			t.Errorf("%s: argv %q, warnings %q", engine, p.Argv, p.Warnings)
		}
	}
	in.Engine, in.WaitForIPv6 = "container", false
	// As root no user wrapper runs: a wrapper of its own checks the program
	// (Apple's container alone says only "failed to start process"), or the
	// wait does.
	in.RunAsRoot = true
	wantRoot := []string{"img:1", "sh", "-c", execChecked, "sh", "ansible-playbook", "site.yml"}
	if got := build(t, in).Argv; !reflect.DeepEqual(got[len(got)-len(wantRoot):], wantRoot) {
		t.Errorf("as root: argv = %q\nwant tail %q", got, wantRoot)
	}
	in.WaitForIPv6 = true
	wantRootV6 := []string{"img:1", "sh", "-c", waitIPv6Shell, "sh", "ansible-playbook", "site.yml"}
	if got := build(t, in).Argv; !reflect.DeepEqual(got[len(got)-len(wantRootV6):], wantRootV6) || !strings.HasSuffix(waitIPv6Shell, execChecked) {
		t.Errorf("as root with the wait: argv = %q\nwant tail %q, the wait ending in execChecked", got, wantRootV6)
	}
	in.RunAsRoot, in.WaitForIPv6 = false, false
	// An image without /etc/ssh: the redirect's own error is silenced too.
	if !strings.Contains(passwdShell, `2>/dev/null >>/etc/ssh/ssh_config`) {
		t.Errorf("passwdShell: %s", passwdShell)
	}
	// No agent, an image of the host's architecture: neither flag.
	in.SSHAuthSock, in.Rosetta = "", false
	for _, a := range build(t, in).Argv {
		if a == "--ssh" || a == "--rosetta" {
			t.Errorf("%s without a reason", a)
		}
	}
	// SELinux is ignored (said so), the host network and mount options
	// refused, the debug launcher too.
	in.SELinux = "disable"
	p = build(t, in)
	if len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "selinux") || slices.Contains(p.Argv, "--security-opt") {
		t.Errorf("selinux: warnings %q, argv %q", p.Warnings, p.Argv)
	}
	in.SELinux = ""
	in.Exists = existsIn("/home/u/data")
	for want, mod := range map[string]func(*Inputs){
		`network = "host"`: func(i *Inputs) { i.Network = "host" },
		"option O":         func(i *Inputs) { i.ExtraMounts = []string{"/home/u/data:/data:O"} },
		"launcher mode needs HookSocket": func(i *Inputs) {
			i.LauncherFile, i.EventDir, i.HookCmdFile, i.HookEventFile = "/x/l.py", "/x/ev", "c", "e"
		},
	} {
		c := in
		mod(&c)
		if _, err := Build(c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v", want, err)
		}
	}
	// Launcher mode: the socket is published and the launcher listens on it.
	l := in
	l.LauncherFile, l.EventDir, l.HookSocket = "/x/l.py", "/x/ev", "/tmp/tgs-1/h.sock"
	argv := build(t, l).Argv
	if !hasPair(argv, "--publish-socket", "/tmp/tgs-1/h.sock:"+ContainerHookSocket) ||
		!hasPair(argv, "-e", "TANGSIBLE_HOOK_LISTEN="+ContainerHookSocket) {
		t.Errorf("launcher argv %q", argv)
	}
	for _, a := range argv {
		if strings.HasPrefix(a, "TANGSIBLE_HOOK_PATHS=") {
			t.Errorf("FIFO paths with a socket: %q", a)
		}
	}
	in.ExtraMounts = []string{"/home/u/data:/data:ro,z"}
	p = build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/data:/data:ro") || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "option z is ignored") {
		t.Errorf("ro,z: argv %q, warnings %q", p.Argv, p.Warnings)
	}
}

func TestRunsAsRoot(t *testing.T) {
	for _, c := range []struct {
		engine   string
		root     bool
		hostUser bool
		rootful  bool
		want     bool
	}{{"podman", false, false, false, true}, {"", false, false, false, true}, {"podman", true, false, false, true},
		{"podman", false, true, false, false}, {"", false, true, false, false},
		{"docker", false, false, false, true}, {"docker", true, false, false, true},
		{"docker", false, true, false, true}, // docker has no keep-id
		{"docker", false, false, true, false}, {"docker", false, true, true, false},
		{"container", false, false, false, true}, {"container", false, true, false, true}} {
		if got := RunsAsRoot(c.engine, c.root, c.hostUser, c.rootful); got != c.want {
			t.Errorf("RunsAsRoot(%q, %v, %v, %v) = %v", c.engine, c.root, c.hostUser, c.rootful, got)
		}
	}
}

// podman by default: root, carrying the host user's name like docker does -
// no keep-id (its first start of an image copies the image's files), no
// passwd entry or home tmpfs, root's home, the name made a second name of root.
func TestBuildPodmanDefault(t *testing.T) {
	in := base()
	in.HostUser = false
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	in.HostEnv = []string{"USER=klaus", "LOGNAME=klaus"}
	p := build(t, in)
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--user=root",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-e", "HOME=/root", "-e", "USER=klaus", "-e", "LOGNAME=klaus",
		"img:1", "sh", "-c", passwdShell, "klaus", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
	// ~/.ssh goes to root's home.
	in.SSHDir = "/home/u/.ssh"
	if !hasPair(build(t, in).Argv, "-v", "/home/u/.ssh:/root/.ssh:ro") {
		t.Error("ssh dir not in /root")
	}
	// run_as_root = true is plain root: no name, no wrapper.
	in.RunAsRoot = true
	for _, a := range build(t, in).Argv {
		if strings.HasPrefix(a, "USER=") || a == passwdShell {
			t.Errorf("%q in a plain root run", a)
		}
	}
	// run_as_root = false: the host user, no wrapper.
	in.RunAsRoot, in.HostUser = false, true
	p = build(t, in)
	if !slices.Contains(p.Argv, "--userns=keep-id") || slices.Contains(p.Argv, passwdShell) || slices.Contains(p.Argv, "USER=klaus") {
		t.Errorf("host user mode: %q", p.Argv)
	}
	// docker ignores run_as_root = false: no keep-id there.
	in.Engine = "docker"
	if slices.Contains(build(t, in).Argv, "--userns=keep-id") {
		t.Error("docker has no keep-id")
	}
}

// Rootful docker: the host's ids, group root for the entrypoint's passwd
// write, a tmpfs home, and the wrapper that names the user and keeps HOME.
func TestBuildDockerRootful(t *testing.T) {
	in := base()
	in.Engine = "docker"
	in.Rootful, in.UID, in.GID = true, 1000, 1001
	in.Playbook = "site.yml"
	in.Name = "tgs-1"
	in.HostEnv = []string{"USER=klaus"}
	p := build(t, in)
	want := []string{"run", "--rm", "-i", "--name", "tgs-1", "--user=1000:1001", "--group-add=0",
		"--tmpfs", "/runner/home:rw,mode=1777",
		"-w", "/home/u/proj", "-v", "/home/u/proj:/home/u/proj",
		"-e", "HOME=/runner/home", "-e", "USER=klaus", "-e", "LOGNAME=klaus",
		"img:1", "sh", "-c", passwdShellUser, "klaus", "/runner/home", "ansible-playbook", "site.yml"}
	if !reflect.DeepEqual(p.Argv, want) {
		t.Errorf("argv = %q\nwant   %q", p.Argv, want)
	}
	for _, a := range p.Argv {
		if strings.HasPrefix(a, "--userns") || strings.HasPrefix(a, "--passwd-entry") || a == "--user=root" {
			t.Errorf("flag %q in a rootful docker command", a)
		}
	}
	// ~/.ssh goes to the tmpfs home, as with podman.
	in.SSHDir = "/home/u/.ssh"
	if p = build(t, in); !hasPair(p.Argv, "-v", "/home/u/.ssh:/runner/home/.ssh:ro") {
		t.Errorf("ssh dir not in the home: %q", p.Argv)
	}
	// No usable user name: no wrapper, the entrypoint's own entry stays.
	in.HostEnv = nil
	for _, a := range build(t, in).Argv {
		if a == passwdShellUser || strings.HasPrefix(a, "USER=") {
			t.Errorf("%q without a host user", a)
		}
	}
	// Rootless is untouched by the flag being off.
	in.Rootful = false
	if p = build(t, in); !slices.Contains(p.Argv, "--user=root") {
		t.Errorf("rootless: %q", p.Argv)
	}
}

// The passwd wrapper, run for real in a scratch directory standing in for
// /etc: it replaces the entrypoint's line for the uid, keeps the others,
// leaves HOME right, and does nothing when it cannot write.
func TestPasswdShellUser(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	passwd := filepath.Join(dir, "passwd")
	script := strings.ReplaceAll(passwdShellUser, "/etc/passwd", passwd)
	uid := fmt.Sprint(os.Getuid())
	orig := "root:x:0:0:root:/root:/bin/bash\n" + uid + ":x:" + uid + ":0:container user:/runner:/bin/bash\n"
	if os.Getuid() == 0 {
		t.Skip("the uid line would be root's own")
	}
	if err := os.WriteFile(passwd, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o777); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(sh, "-c", script, "klaus", home, "sh", "-c", `echo "$HOME"`).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != home {
		t.Errorf("HOME = %q, want %q", out, home)
	}
	got, _ := os.ReadFile(passwd)
	want := "root:x:0:0:root:/root:/bin/bash\nklaus:x:" + uid + ":" + fmt.Sprint(os.Getgid()) + "::" + home + ":/bin/sh\n"
	if string(got) != want {
		t.Errorf("passwd = %q\nwant     %q", got, want)
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".passwd.*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
	// A passwd that cannot be written stays as it is.
	if err := os.WriteFile(passwd, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(passwd, 0o444); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(sh, "-c", script, "klaus", home, "true").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, _ := os.ReadFile(passwd); string(got) != orig {
		t.Errorf("read-only passwd changed: %q", got)
	}
}

func TestNoUserFailure(t *testing.T) {
	if !NoUserFailure("No user exists for uid 1000\n") || NoUserFailure("Permission denied") {
		t.Error("NoUserFailure")
	}
}

func TestSSHDirWritableMount(t *testing.T) {
	in := base()
	in.SSHDir = "/home/u/.ssh"
	p := build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/.ssh:/runner/home/.ssh:ro") {
		t.Errorf("default must stay read-only: %q", p.Argv)
	}
	in.SSHDirWritable = true
	p = build(t, in)
	if !hasPair(p.Argv, "-v", "/home/u/.ssh:/runner/home/.ssh") {
		t.Errorf("writable mount missing: %q", p.Argv)
	}
	if hasPair(p.Argv, "-v", "/home/u/.ssh:/runner/home/.ssh:ro") {
		t.Errorf("writable mount must not also be read-only: %q", p.Argv)
	}
}

// The inventory ansible's configuration names (ansible.cfg, ANSIBLE_INVENTORY)
// is mounted like an -i one when the run has none of its own, and not when it
// has.
func TestConfiguredInventoryIsMountedLikeAnArgument(t *testing.T) {
	in := base()
	in.Exists = existsIn("/srv/inv/hosts.ini", "/srv/inv/group_vars")
	in.IsDir = dirsIn("/srv/inv/group_vars")
	in.ConfigInventory = []string{"/srv/inv/hosts.ini"}
	want := []string{"/srv/inv/hosts.ini", "/srv/inv/group_vars"}
	p := build(t, in)
	if got := mountHosts(p); !reflect.DeepEqual(got, want) {
		t.Errorf("mounts = %q, want %q", got, want)
	}
	if envHas(p.Env, "ANSIBLE_INVENTORY=") {
		t.Errorf("ansible.cfg is read in the container, no variable needed: %q", p.Env)
	}

	in.ConfigInventoryEnv = true
	if p := build(t, in); !envHas(p.Env, "ANSIBLE_INVENTORY=/srv/inv/hosts.ini") {
		t.Errorf("an inventory from the environment is handed on: %q", p.Env)
	}

	for _, args := range [][]string{{"-i", "/other"}, {"--inventory=/other"}, {"-iother"}} {
		in.Args = args
		if got := mountHosts(build(t, in)); len(got) != 0 {
			t.Errorf("%q has its own inventory, still mounted %q", args, got)
		}
	}
}

func TestEngineSupportedRefusesPodmanAndDockerOnMacOS(t *testing.T) {
	for _, engine := range []string{EnginePodman, EngineDocker} {
		err := EngineSupported(engine, "darwin")
		if err == nil || !strings.Contains(err.Error(), "not supported on macOS") || !strings.Contains(err.Error(), "engine = \"container\"") {
			t.Errorf("%s on darwin: %v", engine, err)
		}
		if err := EngineSupported(engine, "linux"); err != nil {
			t.Errorf("%s on linux: %v", engine, err)
		}
	}
	if err := EngineSupported(EngineContainer, "darwin"); err != nil {
		t.Errorf("container on darwin: %v", err)
	}
}

func TestPullKeychainHintNamesTheRegistryToLogOutOf(t *testing.T) {
	out := `Error: error querying keychain for r.example.com (cause: "queryError(\"query failure: unhandledError(status: -25308)\")")`
	if !KeychainFailure(out) || KeychainFailure("Error: manifest unknown") {
		t.Errorf("KeychainFailure misjudges")
	}
	h := PullKeychainHint("r.example.com/team/ee:1")
	if !strings.Contains(h, "container registry logout r.example.com)") || !strings.Contains(h, AppleKeychainIssue) {
		t.Errorf("hint: %s", h)
	}
	for name, want := range map[string]string{"r.example.com/t/x:1": "r.example.com", "localhost:5000/x": "localhost:5000", "team/x": "", "x": ""} {
		if got := Registry(name); got != want {
			t.Errorf("Registry(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestConfiguredInventoryHostListIsNotHandedOn(t *testing.T) {
	in := base()
	in.Exists = existsIn()
	in.ConfigInventory = []string{"/home/u/proj/web1", "/home/u/proj/web2"} // "web1,web2," resolved as paths
	in.ConfigInventoryEnv = true
	if p := build(t, in); envHas(p.Env, "ANSIBLE_INVENTORY=") {
		t.Errorf("paths that do not exist must not replace a host list: %q", p.Env)
	}
}

func envHas(env []string, prefix string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			return true
		}
	}
	return false
}

func TestApplePullArchLeavesAUsersChoiceAlone(t *testing.T) {
	if got := ApplePullArch(nil, "arm64", ""); got != "arm64" {
		t.Errorf("no choice: %q", got)
	}
	for _, extra := range [][]string{{"--arch", "amd64"}, {"-a", "amd64"}, {"--platform=linux/amd64"}, {"--os", "linux"}} {
		if got := ApplePullArch(extra, "arm64", ""); got != "" {
			t.Errorf("%v: %q", extra, got)
		}
	}
	if got := ApplePullArch([]string{"--max-concurrent-downloads", "2"}, "arm64", ""); got != "arm64" {
		t.Errorf("unrelated flag: %q", got)
	}
	if got := ApplePullArch(nil, "arm64", "linux/amd64"); got != "" {
		t.Errorf("CONTAINER_DEFAULT_PLATFORM: %q", got)
	}
	if !UnsupportedPlatform(`Error: unsupported platform Platform(osVersion: nil, osFeatures: nil, variant: Optional("v8"), _rawOS: "linux", _rawArch: "arm64")`) {
		t.Error("UnsupportedPlatform misses container 1.8.0's error")
	}
}

// An image without ansible-core: the wrapper names the missing program. The
// shell's own message said "claude: line 1: exec: ansible-playbook: not
// found", with the host user's name where a program was expected.
func TestPasswdShells_MissingProgramIsNamed(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	passwd := filepath.Join(dir, "passwd")
	sshConfig := filepath.Join(dir, "ssh_config")
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passwd, []byte("root:x:0:0:root:/root:/bin/bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := strings.NewReplacer("/etc/passwd", passwd, "/etc/ssh/ssh_config", sshConfig)
	for _, c := range []struct {
		name string
		args []string // for sh -c script ...
	}{
		{"rootless root", []string{paths.Replace(passwdShell), "klaus"}},
		{"rootful docker", []string{paths.Replace(passwdShellUser), "klaus", home}},
	} {
		t.Run(c.name, func(t *testing.T) {
			missing := append(append([]string{"-c"}, c.args...), "no-such-program-xyz", "--version")
			cmd := exec.Command(sh, missing...)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			err := cmd.Run()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 127 {
				t.Fatalf("exit = %v, want status 127", err)
			}
			if !strings.Contains(stderr.String(), "no-such-program-xyz is not in this image") {
				t.Errorf("stderr = %q", stderr.String())
			}
			if strings.Contains(stderr.String(), "klaus") {
				t.Errorf("the user's name shows in the message: %q", stderr.String())
			}

			// A program that exists still runs, and its status comes through.
			ok := append(append([]string{"-c"}, c.args...), "sh", "-c", "echo fine; exit 3")
			out, err := exec.Command(sh, ok...).Output()
			if !errors.As(err, &ee) || ee.ExitCode() != 3 || strings.TrimSpace(string(out)) != "fine" {
				t.Errorf("an existing program: out=%q err=%v", out, err)
			}
		})
	}
}
