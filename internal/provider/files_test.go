package provider

import (
	"context"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kevin/log-tui/internal/config"
)

func TestListFiles(t *testing.T) {
	dir := t.TempDir()
	d := func(day string) string { return filepath.Join(dir, "prod-"+day+".log") }
	for i, day := range []string{"2026-11-05", "2026-11-04", "2026-11-03", "2026-11-02"} {
		appendFile(t, d(day), "x\n")
		touch(t, d(day), time.Duration(i)*24*time.Hour+time.Minute)
	}
	appendFile(t, filepath.Join(dir, "prod-notadate.log"), "x\n")
	pattern := filepath.Join(dir, "prod-%Y-%m-%d.log")
	list := func(max int, since time.Time, current string) []string {
		t.Helper()
		got, err := listFiles(pattern, max, since, current, localSource)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := []string{d("2026-11-05"), d("2026-11-04")}
	if got := list(2, time.Time{}, ""); !reflect.DeepEqual(got, want) {
		t.Fatal("tri / limite:", got)
	}
	// Le fichier suivi garde son onglet, même hors limite ou hors rétention.
	want = []string{d("2026-11-05"), d("2026-11-02")}
	if got := list(2, time.Time{}, d("2026-11-02")); !reflect.DeepEqual(got, want) {
		t.Fatal("fichier suivi:", got)
	}
	want = []string{d("2026-11-05"), d("2026-11-04"), d("2026-11-02")}
	if got := list(10, time.Now().Add(-36*time.Hour), d("2026-11-02")); !reflect.DeepEqual(got, want) {
		t.Fatal("rétention:", got)
	}
	// Chemin fixe : pas d'onglets.
	if got, err := listFiles(d("2026-11-05"), 10, time.Time{}, "", localSource); got != nil || err != nil {
		t.Fatal(got, err)
	}
}

func TestFetchFileThenSwitchWithoutDuplicates(t *testing.T) {
	dir := t.TempDir()
	pattern := filepath.Join(dir, "file-*.log")
	a, b := filepath.Join(dir, "file-a.log"), filepath.Join(dir, "file-b.log")
	appendFile(t, a, "a1\n")
	touch(t, a, time.Hour)
	appendFile(t, b, "b1\n")
	touch(t, b, time.Minute)

	st := &State{}
	follow := func() []string {
		t.Helper()
		got, err := fetchDated(pattern, time.UTC, time.Now(), 1<<20, st, localSource)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	tab := func(f string) []string {
		t.Helper()
		got, err := fetchFile(f, 1<<20, st, localSource)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	follow() // suit b
	if got := tab(a); !reflect.DeepEqual(got, []string{"a1"}) || st.File != b {
		t.Fatal(got, st.File)
	}
	if got := tab(a); len(got) != 0 {
		t.Fatal("doublons onglet:", got)
	}
	if got := tab(b); len(got) != 0 {
		t.Fatal("doublons fichier suivi:", got)
	}
	appendFile(t, b, "b2\n")
	touch(t, b, time.Minute)
	appendFile(t, a, "a2\n")
	touch(t, a, 0)
	if got := follow(); !reflect.DeepEqual(got, []string{"b2", "a2"}) {
		t.Fatal("bascule:", got)
	}
	if st.PrevFile != b || st.PrevN != 1 || st.File != a {
		t.Fatal("attribution:", st.PrevFile, st.PrevN, st.File)
	}
	follow()
	if st.PrevN != 0 {
		t.Fatal("PrevN doit être remis à zéro")
	}
}

func TestSFTPFiles(t *testing.T) {
	var out atomic.Value
	host, port := startSSHServer(t, &out)
	dir := t.TempDir()
	old, cur := filepath.Join(dir, "p-2026-11-04.log"), filepath.Join(dir, "p-2026-11-05.log")
	appendFile(t, old, "o1\n")
	touch(t, old, time.Hour)
	appendFile(t, cur, "c1\n")

	p, _ := New(config.Provider{
		Name: "x", Type: "sftp", Host: host, Port: port, User: "u", Password: "pw",
		InsecureHostKey: true, Path: filepath.Join(dir, "p-%Y-%m-%d.log"), InitialBytes: 1 << 20,
	})
	defer p.Close()
	mf := p.(MultiFile)
	files, err := mf.Files(context.Background(), &State{}, time.Time{})
	if err != nil || !reflect.DeepEqual(files, []string{cur, old}) {
		t.Fatal(files, err)
	}
	got, err := mf.FetchFile(context.Background(), old, &State{})
	if err != nil || !reflect.DeepEqual(got, []string{"o1"}) {
		t.Fatal(got, err)
	}
}
