package ansibleconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fromText(t *testing.T, cwd string, env map[string]string, files map[string]string, writable bool) map[string]Entry {
	t.Helper()
	read := func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("absent")
	}
	entries := FromFiles(cwd, "/home/u", func(k string) string { return env[k] }, read, func(string) bool { return writable })
	m := map[string]Entry{}
	for _, e := range entries {
		m[e.Name] = e
	}
	return m
}

func TestFromFilesReadsDefaultsSection(t *testing.T) {
	cfg := "# comment\n[defaults]\nfact_caching = jsonfile ; inline\nfact_caching_connection: ../cache\nforks = ignored\n[ssh_connection]\nlog_path = ignored\n"
	m := fromText(t, "/p", nil, map[string]string{"/p/ansible.cfg": cfg}, false)
	for name, want := range map[string]string{
		"CACHE_PLUGIN":            `"jsonfile"`,
		"CACHE_PLUGIN_CONNECTION": `"../cache"`,
	} {
		if got := string(m[name].Value); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
		if m[name].Origin != "/p/ansible.cfg" {
			t.Errorf("%s origin %q", name, m[name].Origin)
		}
	}
	if len(m) != 2 {
		t.Errorf("a key outside [defaults], or one not asked for, was read: %v", m)
	}
}

// compact is a JSON value without the white space ansible-config indents
// lists with.
func compact(b json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return string(b)
	}
	return buf.String()
}

func TestFromFilesPathLists(t *testing.T) {
	cfg := "[defaults]\nroles_path = ./shared:~/r:/abs/roles\ncollections_paths = colls\ninventory = inv/a.ini, /x/b.ini\n"
	m := fromText(t, "/p", nil, map[string]string{"/p/ansible.cfg": cfg}, false)
	for name, want := range map[string]string{
		"DEFAULT_ROLES_PATH": `["/p/shared","/home/u/r","/abs/roles"]`,
		"COLLECTIONS_PATHS":  `["/p/colls"]`,
		"DEFAULT_HOST_LIST":  `["/p/inv/a.ini","/x/b.ini"]`,
	} {
		if got := string(m[name].Value); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	env := map[string]string{"ANSIBLE_ROLES_PATH": "r1:r2", "ANSIBLE_INVENTORY": "h.ini", "ANSIBLE_COLLECTIONS_PATH": "/c"}
	m = fromText(t, "/p", env, map[string]string{"/p/ansible.cfg": cfg}, false)
	for name, want := range map[string]string{
		"DEFAULT_ROLES_PATH": `["/p/r1","/p/r2"]`,
		"COLLECTIONS_PATHS":  `["/c"]`,
		"DEFAULT_HOST_LIST":  `["/p/h.ini"]`,
	} {
		if got := string(m[name].Value); got != want {
			t.Errorf("env: %s = %s, want %s", name, got, want)
		}
	}
}

func TestFromFilesEnvironmentWinsAndIsRelativeToCwd(t *testing.T) {
	cfg := "[defaults]\nlog_path = /from/file.log\n"
	m := fromText(t, "/p", map[string]string{"ANSIBLE_LOG_PATH": "run.log"}, map[string]string{"/p/ansible.cfg": cfg}, false)
	if e := m["DEFAULT_LOG_PATH"]; string(e.Value) != `"/p/run.log"` || e.Origin != "env: ANSIBLE_LOG_PATH" {
		t.Errorf("got %+v", e)
	}
}

func TestFromFilesSkipsConfigInWorldWritableDirectory(t *testing.T) {
	files := map[string]string{"/p/ansible.cfg": "[defaults]\nlog_path = /x.log\n"}
	if m := fromText(t, "/p", nil, files, true); len(m) != 0 {
		t.Errorf("read a config file from a world-writable directory: %v", m)
	}
}

func TestFromFilesAnsibleConfigAndFallbackOrder(t *testing.T) {
	files := map[string]string{
		"/etc/ansible/ansible.cfg": "[defaults]\nlog_path = /etc.log\n",
		"/home/u/.ansible.cfg":     "[defaults]\nlog_path = /home.log\n",
	}
	if m := fromText(t, "/p", nil, files, false); string(m["DEFAULT_LOG_PATH"].Value) != `"/home.log"` {
		t.Errorf("home before /etc: %v", m)
	}
	m := fromText(t, "/p", map[string]string{"ANSIBLE_CONFIG": "/c/my.cfg"}, map[string]string{"/c/my.cfg": "[defaults]\nlog_path = x.log\n", "/home/u/.ansible.cfg": files["/home/u/.ansible.cfg"]}, false)
	if e := m["DEFAULT_LOG_PATH"]; string(e.Value) != `"/c/x.log"` {
		t.Errorf("relative to the file that names it: %+v", e)
	}
}

func TestFromFilesNothingConfigured(t *testing.T) {
	if m := fromText(t, "/p", nil, nil, false); len(m) != 0 {
		t.Errorf("entries without any configuration: %v", m)
	}
}

// The reader must agree with ansible itself. Skipped without an ansible-config.
func TestFromFilesAgreesWithAnsibleConfig(t *testing.T) {
	bin, err := exec.LookPath("ansible-config")
	if err != nil {
		t.Skip("no ansible-config")
	}
	fixtures := map[string]struct {
		cfg string
		env map[string]string
	}{
		"ini":      {"[defaults]\nfact_caching = jsonfile\nfact_caching_connection = /var/tmp/facts\nlog_path = /var/tmp/a.log\n", nil},
		"relative": {"[defaults]\nfact_caching = jsonfile\nfact_caching_connection = cache\nlog_path = logs/a.log\n", nil},
		"colon":    {"[defaults]\nfact_caching = yaml\nfact_caching_connection: /var/tmp/y\n", nil},
		"comment":  {"[defaults]\n# whole line\nfact_caching = jsonfile  # stays\nfact_caching_connection = /var/tmp/c ; goes\n", nil},
		"env":      {"[defaults]\nlog_path = /var/tmp/a.log\n", map[string]string{"ANSIBLE_LOG_PATH": "/var/tmp/env.log", "ANSIBLE_CACHE_PLUGIN": "jsonfile", "ANSIBLE_CACHE_PLUGIN_CONNECTION": "/var/tmp/envc"}},
		"paths":    {"[defaults]\nroles_path = shared:/var/tmp/roles\ncollections_path = colls\ninventory = inv/hosts.ini\n", nil},
		"envpaths": {"[defaults]\n", map[string]string{"ANSIBLE_ROLES_PATH": "a:/var/tmp/b", "ANSIBLE_COLLECTIONS_PATH": "/var/tmp/c", "ANSIBLE_INVENTORY": "/var/tmp/h.ini"}},
		"none":     {"[defaults]\n", nil},
	}
	for name, f := range fixtures {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "ansible.cfg"), []byte(f.cfg), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			env := []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8"}
			for k, v := range f.env {
				env = append(env, k+"="+v)
			}
			cmd := exec.Command(bin, "dump", "--format", "json")
			cmd.Dir, cmd.Env = dir, env
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var dump []Entry
			if err := json.Unmarshal(out, &dump); err != nil {
				t.Fatal(err)
			}
			getenv := func(k string) string {
				for _, e := range env {
					if v, ok := strings.CutPrefix(e, k+"="); ok {
						return v
					}
				}
				return ""
			}
			canon, _ := filepath.EvalSymlinks(dir)
			got := map[string]Entry{}
			for _, e := range FromFiles(canon, canon, getenv, os.ReadFile, func(string) bool { return false }) {
				got[e.Name] = e
			}
			for _, e := range dump {
				if _, ours := map[string]bool{"CACHE_PLUGIN": true, "CACHE_PLUGIN_CONNECTION": true, "DEFAULT_LOG_PATH": true, "DEFAULT_ROLES_PATH": true, "COLLECTIONS_PATHS": true, "DEFAULT_HOST_LIST": true}[e.Name]; !ours {
					continue
				}
				g, ok := got[e.Name]
				if e.Origin == "default" {
					if ok {
						t.Errorf("%s: ansible says default, reader found %s", e.Name, g.Value)
					}
					continue
				}
				if !ok {
					t.Errorf("%s: ansible has %s (%s), reader found nothing", e.Name, e.Value, e.Origin)
					continue
				}
				if compact(e.Value) != compact(g.Value) {
					t.Errorf("%s: ansible %s, reader %s", e.Name, e.Value, g.Value)
				}
			}
		})
	}
}
