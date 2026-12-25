package requirements

import "testing"

func TestParseArgs(t *testing.T) {
	o, err := ParseArgs([]string{"roles/x", "-o", "r.yml", "--versions"})
	if err != nil || o.Dir != "roles/x" || o.File != "r.yml" || !o.Versions || o.Stdout {
		t.Fatalf("got %+v, %v", o, err)
	}
	if o, err = ParseArgs([]string{"--output=a.yml", "--stdout"}); err == nil {
		t.Fatalf("--stdout with --output should be refused: %+v", o)
	}
	for _, bad := range [][]string{{"-x"}, {"a", "b"}, {"-o"}, {"-o", "--versions"}, {"--output="}} {
		if _, err := ParseArgs(bad); err == nil {
			t.Errorf("%v should be refused", bad)
		}
	}
}
