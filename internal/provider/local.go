package provider

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/kevin/log-tui/internal/config"
)

// Local lit un fichier du disque (le chemin peut contenir des directives de date).
type Local struct {
	cfg config.Provider
	loc *time.Location
}

func (l *Local) Close() error { return nil }

func (l *Local) Fetch(_ context.Context, st *State) ([]string, error) {
	loc := l.loc
	if loc == nil {
		loc = time.Local
	}
	return fetchDated(l.cfg.Path, loc, time.Now(), l.cfg.InitialBytes, st, localSource)
}

func (l *Local) Files(_ context.Context, st *State, since time.Time) ([]string, error) {
	return listFiles(l.cfg.Path, l.cfg.MaxFiles, since, st.File, localSource)
}

func (l *Local) FetchFile(_ context.Context, file string, st *State) ([]string, error) {
	return fetchFile(file, l.cfg.InitialBytes, st, localSource)
}

var localSource = source{open: openLocal, list: listLocal}

func listLocal(pattern string) ([]match, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []match
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			continue
		}
		out = append(out, match{p, fi.ModTime()})
	}
	return out, nil
}

func openLocal(path string) (io.ReaderAt, int64, func() error, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, nil, err
	}
	return f, fi.Size(), f.Close, nil
}
