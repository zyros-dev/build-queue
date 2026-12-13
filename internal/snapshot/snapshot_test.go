package snapshot

import (
	"reflect"
	"testing"
)

func TestNeedAndGone(t *testing.T) {
	have := Manifest{"a": "1:-", "b": "2:-", "c": "3:-"}
	want := Manifest{"a": "1:-", "b": "9:-", "d": "4:x"}
	if got := Need(have, want); !reflect.DeepEqual(got, []string{"b", "d"}) {
		t.Fatalf("need: %v", got)
	}
	if got := Gone(have, want); !reflect.DeepEqual(got, []string{"c"}) {
		t.Fatalf("gone: %v", got)
	}
}

func TestIDIsStableAndSensitive(t *testing.T) {
	a := ID(Manifest{"x": "1:-", "y": "2:-"})
	if a != ID(Manifest{"y": "2:-", "x": "1:-"}) || len(a) != 12 {
		t.Fatal("id should not depend on order")
	}
	if a == ID(Manifest{"x": "1:x", "y": "2:-"}) {
		t.Fatal("id should change with content")
	}
}

func TestCheckPath(t *testing.T) {
	for _, ok := range []string{"a", "a/b.txt", ".github/x", "a b/c"} {
		if err := CheckPath(ok); err != nil {
			t.Errorf("%q should be allowed: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../x", "a//b", "./a", "a\nb", ".."} {
		if err := CheckPath(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
