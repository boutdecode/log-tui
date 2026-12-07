// Package scheduler orchestre la récupération des providers et leur stockage.
package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/kevin/log-tui/internal/config"
	"github.com/kevin/log-tui/internal/parse"
	"github.com/kevin/log-tui/internal/provider"
	"github.com/kevin/log-tui/internal/store"
)

// FetchedMsg est émis à la fin de chaque récupération.
type FetchedMsg struct {
	Name string
	Gen  int
	New  int
	// Errors compte les lignes de niveau error/fatal du lot, Sample est le message de la première.
	Errors int
	Sample string
	Err    error
	At     time.Time
	Dur    time.Duration
	// Files liste les fichiers du motif (jokers / dates), nil sinon.
	Files []string
}

// FileFetchedMsg est émis après la lecture d'un fichier demandé par un onglet.
type FileFetchedMsg struct {
	Name  string
	File  string
	Epoch int
	New   int
	Err   error
}

// TickMsg signale que l'intervalle d'un provider est écoulé.
type TickMsg struct {
	Name string
	Gen  int
}

type entry struct {
	cfg  config.Provider
	prov provider.Provider
	mu   sync.Mutex // sérialise les récupérations d'un même provider
}

// Runner gère l'ensemble des providers.
type Runner struct {
	store     *store.Store
	retention time.Duration
	byName    map[string]*entry
	order     []string
}

// New instancie les providers de la config.
func New(cfg *config.Config, st *store.Store) (*Runner, error) {
	r := &Runner{store: st, retention: cfg.Retention, byName: map[string]*entry{}}
	for _, pc := range cfg.Providers {
		p, err := provider.New(pc)
		if err != nil {
			return nil, fmt.Errorf("provider %q: %w", pc.Name, err)
		}
		r.byName[pc.Name] = &entry{cfg: pc, prov: p}
		r.order = append(r.order, pc.Name)
	}
	return r, nil
}

// Names retourne les providers dans l'ordre de la config.
func (r *Runner) Names() []string { return r.order }

// Interval retourne l'intervalle d'un provider.
func (r *Runner) Interval(name string) time.Duration { return r.byName[name].cfg.Interval }

// Kind retourne "type host" pour l'affichage.
func (r *Runner) Kind(name string) string {
	c := r.byName[name].cfg
	if c.Host != "" {
		return c.Type + " " + c.Host
	}
	return c.Type
}

// Close ferme les connexions.
func (r *Runner) Close() {
	for _, e := range r.byName {
		e.prov.Close()
	}
}

// Tick programme le prochain tick d'un provider.
func (r *Runner) Tick(name string, gen int) tea.Cmd {
	return tea.Tick(r.byName[name].cfg.Interval, func(time.Time) tea.Msg {
		return TickMsg{Name: name, Gen: gen}
	})
}

// Fetch récupère, analyse et stocke les nouvelles lignes d'un provider.
func (r *Runner) Fetch(ctx context.Context, name string, gen int) tea.Cmd {
	e := r.byName[name]
	return func() tea.Msg {
		e.mu.Lock()
		defer e.mu.Unlock()
		start := time.Now()
		res, err := r.fetch(ctx, e)
		return FetchedMsg{Name: name, Gen: gen, New: res.New, Errors: res.Errors, Sample: res.Sample,
			Err: err, At: time.Now(), Dur: time.Since(start), Files: res.Files}
	}
}

// FetchFile lit les nouvelles lignes d'un fichier précis d'un provider.
func (r *Runner) FetchFile(ctx context.Context, name, file string, epoch int) tea.Cmd {
	e := r.byName[name]
	return func() tea.Msg {
		e.mu.Lock()
		defer e.mu.Unlock()
		n, err := r.fetchFile(ctx, e, file)
		return FileFetchedMsg{Name: name, File: file, Epoch: epoch, New: n, Err: err}
	}
}

func (r *Runner) fetchFile(ctx context.Context, e *entry, file string) (int, error) {
	mf, ok := e.prov.(provider.MultiFile)
	if !ok {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	st, err := r.loadState(e.cfg.Name)
	if err != nil {
		return 0, err
	}
	lines, err := mf.FetchFile(ctx, file, &st)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	es := make([]parse.Entry, 0, len(lines))
	for _, l := range lines {
		en := parse.Line(l, now)
		en.File = file
		es = append(es, en)
	}
	return len(es), r.save(e.cfg.Name, es, st)
}

func (r *Runner) loadState(name string) (provider.State, error) {
	var st provider.State
	raw, err := r.store.LoadState(name)
	if err != nil {
		return st, err
	}
	if raw != "" && json.Unmarshal([]byte(raw), &st) != nil {
		st = provider.State{} // état corrompu : on repart de zéro
	}
	return st, nil
}

// save insère puis sauvegarde l'état : si l'insertion échoue, l'état n'avance pas.
func (r *Runner) save(name string, es []parse.Entry, st provider.State) error {
	if err := r.store.Insert(name, es); err != nil {
		return err
	}
	data, _ := json.Marshal(st)
	return r.store.SaveState(name, string(data))
}

type result struct {
	New, Errors int
	Sample      string
	Files       []string
}

func (r *Runner) fetch(ctx context.Context, e *entry) (result, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	st, err := r.loadState(e.cfg.Name)
	if err != nil {
		return result{}, err
	}
	lines, err := e.prov.Fetch(ctx, &st)
	if err != nil {
		// Les autres fichiers du motif restent consultables.
		return result{Files: r.files(ctx, e, st)}, err
	}
	now := time.Now()
	es := make([]parse.Entry, 0, len(lines))
	var res result
	for i, l := range lines {
		en := parse.Line(l, now)
		en.File = st.File
		if i < st.PrevN {
			en.File = st.PrevFile
		}
		if en.Level == "error" || en.Level == "fatal" {
			if res.Errors == 0 {
				res.Sample = en.Msg
			}
			res.Errors++
		}
		es = append(es, en)
	}
	res.New = len(es)
	if err := r.save(e.cfg.Name, es, st); err != nil {
		return result{}, err
	}
	if r.retention > 0 {
		_ = r.store.Purge(now.Add(-r.retention))
	}
	res.Files = r.files(ctx, e, st)
	return res, nil
}

// files liste les fichiers à proposer en onglets. Un échec du listage ne fait
// pas échouer la récupération : nil laisse les onglets tels quels.
func (r *Runner) files(ctx context.Context, e *entry, st provider.State) []string {
	mf, ok := e.prov.(provider.MultiFile)
	if !ok {
		return nil
	}
	var since time.Time
	if r.retention > 0 {
		since = time.Now().Add(-r.retention)
	}
	files, _ := mf.Files(ctx, &st, since)
	return files
}
