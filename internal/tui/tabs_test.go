package tui

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/kevin/log-tui/internal/config"
	"github.com/kevin/log-tui/internal/scheduler"
	"github.com/kevin/log-tui/internal/store"
)

// drain exécute une commande et réinjecte les messages produits (hors ticks).
func drain(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = drain(m, c)
		}
	case rowsMsg, scheduler.FileFetchedMsg:
		next, c := m.Update(msg)
		m = drain(next.(Model), c)
	}
	return m
}

func TestFileTabs(t *testing.T) {
	dir := t.TempDir()
	old, cur := filepath.Join(dir, "prod-2026-11-04.log"), filepath.Join(dir, "prod-2026-11-05.log")
	os.WriteFile(old, []byte("from-old\n"), 0o644)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(old, past, past)
	os.WriteFile(cur, []byte("from-current\n"), 0o644)

	cfg, err := config.Parse([]byte("providers:\n  - {name: p, type: local, follow: true, interval: 1ms, path: '" +
		filepath.Join(dir, "prod-*.log") + "'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run, err := scheduler.New(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	m := New(context.Background(), run, st, "", cfg, Options{})
	next, _ := m.Update(run.Fetch(context.Background(), "p", 0)())
	m = next.(Model)
	if m.tabs() != nil {
		t.Fatal("pas d'onglets sur la vue « tous »")
	}
	m.sel = 1
	if want := []string{cur, old}; !reflect.DeepEqual(m.tabs(), want) {
		t.Fatal(m.tabs())
	}
	m = drain(m, m.load())
	if len(m.rows) != 1 {
		t.Fatal("seul le fichier courant est lu:", len(m.rows))
	}

	m = drain(m, m.switchTab(1))
	if m.file != cur || len(m.rows) != 1 || m.rows[0].Msg != "from-current" {
		t.Fatal(m.file, m.rows)
	}
	m = drain(m, m.switchTab(1))
	if m.file != old || m.fileLoading || len(m.rows) != 1 || m.rows[0].Msg != "from-old" {
		t.Fatal(m.file, m.fileLoading, m.rows)
	}
	if m.switchTab(1) != nil {
		t.Fatal("pas d'onglet après le dernier")
	}
	if view := m.View().Content; !strings.Contains(view, "prod-2026-11-04.log") {
		t.Fatal("barre d'onglets absente")
	}
	m = drain(m, m.switchTab(-2))
	if m.file != "" || len(m.rows) != 2 {
		t.Fatal("tous:", m.file, len(m.rows))
	}
}

func TestTabLabelsAndOverflow(t *testing.T) {
	if got := tabLabels([]string{"/l/a/app.log", "/l/b/app.log"}); !reflect.DeepEqual(got, []string{"a/app.log", "b/app.log"}) {
		t.Fatal(got)
	}
	var files []string
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		files = append(files, "/l/file-number-"+n+".log")
	}
	m := Model{sel: 1, names: []string{"p"}, files: map[string][]string{"p": files}, file: files[3]}
	bar := clean(m.tabBar(50))
	if !strings.Contains(bar, "file-number-4.log") || !strings.Contains(bar, "‹") || !strings.Contains(bar, "›") {
		t.Fatalf("%q", bar)
	}
}

// Le fichier du jour n'existe pas et l'ancien fichier suivi a disparu : la
// récupération échoue, mais les fichiers présents gardent leurs onglets.
func TestFileTabsWhenFetchFails(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "prod-2000-01-02.log")
	os.WriteFile(other, []byte("still-here\n"), 0o644)

	cfg, err := config.Parse([]byte("providers:\n  - {name: p, type: local, follow: true, interval: 1ms, path: '" +
		filepath.Join(dir, "prod-%Y-%m-%d.log") + "'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run, err := scheduler.New(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()

	m := New(context.Background(), run, st, "", cfg, Options{})
	m.sel = 1
	next, _ := m.Update(run.Fetch(context.Background(), "p", 0)())
	m = next.(Model)
	if m.status["p"].err == nil {
		t.Fatal("erreur attendue")
	}
	if want := []string{other}; !reflect.DeepEqual(m.tabs(), want) {
		t.Fatal("onglets:", m.tabs())
	}
	m = drain(m, m.switchTab(1))
	if len(m.rows) != 1 || m.rows[0].Msg != "still-here" {
		t.Fatal(m.rows, m.fileErr)
	}
}
