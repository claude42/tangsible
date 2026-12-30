package ee

import "testing"

func TestNeedsRosetta(t *testing.T) {
	const (
		multi = `[{"variants":[{"platform":{"architecture":"amd64","os":"linux"}},{"platform":{"architecture":"arm64","os":"linux"}}]}]`
		amd   = `[{"variants":[{"platform":{"architecture":"amd64","os":"linux"}}]}]`
		arm   = `[{"variants":[{"platform":{"architecture":"arm64","os":"linux"}}]}]`
		none  = `[{"variants":[]}]`
	)
	for _, c := range []struct {
		inspect, arch string
		want          bool
	}{
		{multi, "arm64", false}, {amd, "arm64", true}, {arm, "arm64", false},
		{none, "arm64", false}, {amd, "amd64", false},
	} {
		got, err := NeedsRosetta([]byte(c.inspect), c.arch)
		if err != nil || got != c.want {
			t.Errorf("NeedsRosetta(%s, %s) = %v, %v; want %v", c.inspect, c.arch, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "[]", "{"} {
		if _, err := NeedsRosetta([]byte(bad), "arm64"); err == nil {
			t.Errorf("NeedsRosetta(%q): no error", bad)
		}
	}
}
