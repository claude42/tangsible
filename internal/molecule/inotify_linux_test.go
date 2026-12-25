package molecule

import (
	"os"
	"syscall"
	"testing"
)

func TestInotifyInUseSeesThisProcess(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("no /proc")
	}
	if InotifyLimit() == 0 {
		t.Skip("no inotify limit")
	}
	before := InotifyInUse()
	fd, err := syscall.InotifyInit1(0)
	if err != nil {
		t.Skip(err)
	}
	defer syscall.Close(fd)
	if after := InotifyInUse(); after < before+1 {
		t.Fatalf("before %d, after %d", before, after)
	}
}
