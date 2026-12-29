package fs

import "testing"

func TestMountID(t *testing.T) {
	root, err := mountID("/")
	if err != nil {
		t.Fatal(err)
	}
	proc, err := mountID("/proc")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := mountID("/"); again != root || proc == root {
		t.Errorf("/ is %q and then %q, /proc is %q", root, again, proc)
	}
	if top, err := topDir("/proc", mountID); err != nil || top != "/proc" {
		t.Errorf("the top of /proc is %q, %v", top, err)
	}
}
