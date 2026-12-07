package tui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/kevin/log-tui/internal/i18n"
	"github.com/kevin/log-tui/internal/scheduler"
)

// selected retourne le provider sélectionné ("" = tous).
func (m Model) selected() string {
	if m.sel > 0 {
		return m.names[m.sel-1]
	}
	return ""
}

// tabs retourne les fichiers proposés en onglets ; nil si la barre est masquée.
func (m Model) tabs() []string {
	if m.sel == 0 {
		return nil
	}
	files := m.files[m.selected()]
	if m.file != "" && !slices.Contains(files, m.file) {
		// Le fichier affiché est sorti de la liste : il garde son onglet.
		return append(slices.Clone(files), m.file)
	}
	// Un fichier unique n'a un onglet que si le suivi échoue : c'est alors le
	// seul moyen de l'afficher.
	failing := m.status[m.selected()] != nil && m.status[m.selected()].err != nil
	if m.file == "" && (len(files) == 0 || len(files) == 1 && !failing) {
		return nil
	}
	return files
}

func (m Model) tabsH() int {
	if m.tabs() == nil {
		return 0
	}
	return 1
}

func (m *Model) resetTab() { m.file, m.fileLoading, m.fileErr = "", false, nil }

// switchTab passe à l'onglet voisin et lit son fichier.
func (m *Model) switchTab(d int) tea.Cmd {
	files := m.tabs()
	if files == nil {
		return nil
	}
	cur := slices.Index(files, m.file) + 1 // 0 = tous
	next := min(max(cur+d, 0), len(files))
	if next == cur {
		return nil
	}
	file := ""
	if next > 0 {
		file = files[next-1]
	}
	m.resetTab()
	m.file, m.follow = file, true
	m.rows, m.total, m.cursor, m.top = nil, 0, 0, 0
	if file == "" {
		return m.load()
	}
	m.fileLoading = true
	return tea.Batch(m.load(), m.run.FetchFile(m.runCtx, m.selected(), file, m.epoch))
}

func (m Model) onFileFetched(msg scheduler.FileFetchedMsg) (tea.Model, tea.Cmd) {
	if msg.Epoch != m.epoch {
		return m, nil
	}
	if msg.Name == m.selected() && msg.File == m.file {
		m.fileLoading, m.fileErr = false, msg.Err
	}
	if msg.New == 0 {
		return m, nil
	}
	if m.mode == modeStats {
		load := m.load()
		return m, tea.Batch(load, m.loadStats())
	}
	return m, m.load()
}

// tabLabels retourne le nom court de chaque fichier, ou son chemin relatif au
// dossier commun si deux fichiers portent le même nom.
func tabLabels(files []string) []string {
	out := make([]string, len(files))
	seen := map[string]bool{}
	dup := false
	for i, f := range files {
		out[i] = filepath.Base(f)
		dup = dup || seen[out[i]]
		seen[out[i]] = true
	}
	if !dup {
		return out
	}
	common := filepath.Dir(files[0])
	for _, f := range files[1:] {
		for !strings.HasPrefix(f, strings.TrimSuffix(common, "/")+"/") && common != filepath.Dir(common) {
			common = filepath.Dir(common)
		}
	}
	for i, f := range files {
		if rel, err := filepath.Rel(common, f); err == nil {
			out[i] = rel
		}
	}
	return out
}

// tabBar dessine les onglets sur w colonnes, en faisant défiler pour garder
// l'onglet actif visible.
func (m Model) tabBar(w int) string {
	files := m.tabs()
	labels := append([]string{i18n.T("side.all")}, tabLabels(files)...)
	cur := slices.Index(files, m.file) + 1
	items := make([]string, len(labels))
	for i, l := range labels {
		l = " " + clean(l) + " "
		if i == cur {
			items[i] = selFocus.Render(l)
		} else {
			items[i] = dim.Render(l)
		}
	}
	room := w - 2 // marques de défilement
	from, to := cur, cur+1
	used := lipgloss.Width(items[cur])
	for {
		switch {
		case to < len(items) && used+lipgloss.Width(items[to]) <= room:
			used += lipgloss.Width(items[to])
			to++
		case from > 0 && used+lipgloss.Width(items[from-1]) <= room:
			from--
			used += lipgloss.Width(items[from])
		default:
			left, right := " ", ""
			if from > 0 {
				left = dim.Render("‹")
			}
			if to < len(items) {
				right = dim.Render("›")
			}
			return fit(left+strings.Join(items[from:to], "")+right, w)
		}
	}
}
