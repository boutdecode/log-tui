package datepath

import "testing"

func TestGlob(t *testing.T) {
	got := Glob("/l/%%a-%y%j-*.log")
	want := "/l/%a-[0-9][0-9][0-9][0-9][0-9]-*.log"
	if got != want {
		t.Fatal(got)
	}
}
