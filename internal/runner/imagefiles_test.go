package runner

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseImageFiles(t *testing.T) {
	big := strings.Repeat("x", maxImageFile+1)
	out := "6\t/a b/tasks/main.yml\n- a: 1" + // no trailing newline, a space in the name
		"-1\t/missing.yml\n" +
		fmt.Sprintf("%d\t/big.yml\n%s", len(big), big) +
		"7\t/c.yml\nline\n\n\n" + // content that looks like a header: "1\t/x"
		"5\t/d.yml\n1\t/x\n"
	files, err := parseImageFiles(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := string(files["/a b/tasks/main.yml"]); got != "- a: 1" {
		t.Errorf("a = %q", got)
	}
	if got := string(files["/c.yml"]); got != "line\n\n\n" {
		t.Errorf("c = %q", got)
	}
	if got := string(files["/d.yml"]); got != "1\t/x\n" {
		t.Errorf("d = %q", got)
	}
	if _, ok := files["/missing.yml"]; ok {
		t.Error("a missing file is in the result")
	}
	if _, ok := files["/big.yml"]; ok {
		t.Error("a file over the limit is in the result")
	}
	if len(files) != 3 {
		t.Errorf("files = %d", len(files))
	}
}

func TestParseImageFilesTruncatedKeepsWhatWasRead(t *testing.T) {
	files, err := parseImageFiles(strings.NewReader("3\t/a\nabc10\t/b\nshort"))
	if err == nil {
		t.Error("a short file is not an error")
	}
	if string(files["/a"]) != "abc" || len(files) != 1 {
		t.Errorf("files = %v", files)
	}
}

func TestReadImageFilesNeedsAnEnvironment(t *testing.T) {
	old := ExecutionEnvironment()
	SetExecutionEnvironment(nil)
	defer SetExecutionEnvironment(old)
	if _, err := ReadImageFiles(t.Context(), []string{"/a"}); err == nil {
		t.Error("read from the host")
	}
}
