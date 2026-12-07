package provider

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/kevin/log-tui/internal/config"
	"github.com/kevin/log-tui/internal/sshutil"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// SFTP lit incrémentalement un fichier distant (équivalent d'un scp répété,
// mais en ne transférant que les octets nouveaux).
type SFTP struct {
	cfg config.Provider
	loc *time.Location
	mu  sync.Mutex
	ssh *ssh.Client
	cli *sftp.Client
}

func (s *SFTP) connect(ctx context.Context) error {
	if s.cli != nil {
		return nil
	}
	c, err := sshutil.Dial(ctx, s.cfg)
	if err != nil {
		return err
	}
	cli, err := sftp.NewClient(c)
	if err != nil {
		c.Close()
		return err
	}
	s.ssh, s.cli = c, cli
	return nil
}

func (s *SFTP) reset() {
	if s.cli != nil {
		s.cli.Close()
	}
	if s.ssh != nil {
		s.ssh.Close()
	}
	s.cli, s.ssh = nil, nil
}

func (s *SFTP) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reset()
	return nil
}

func (s *SFTP) Fetch(ctx context.Context, st *State) ([]string, error) {
	loc := s.loc
	if loc == nil {
		loc = time.Local
	}
	return s.do(ctx, func(src source) ([]string, error) {
		return fetchDated(s.cfg.Path, loc, time.Now(), s.cfg.InitialBytes, st, src)
	})
}

func (s *SFTP) Files(ctx context.Context, st *State, since time.Time) ([]string, error) {
	return s.do(ctx, func(src source) ([]string, error) {
		return listFiles(s.cfg.Path, s.cfg.MaxFiles, since, st.File, src)
	})
}

func (s *SFTP) FetchFile(ctx context.Context, file string, st *State) ([]string, error) {
	return s.do(ctx, func(src source) ([]string, error) {
		return fetchFile(file, s.cfg.InitialBytes, st, src)
	})
}

// do exécute fn sur la connexion SFTP, établie au besoin.
func (s *SFTP) do(ctx context.Context, fn func(source) ([]string, error)) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.connect(ctx); err != nil {
		return nil, err
	}
	out, err := fn(s.source())
	if err != nil {
		// La connexion est peut-être morte : on la recrée au prochain tour.
		s.reset()
		return nil, err
	}
	return out, nil
}

func (s *SFTP) source() source {
	return source{
		open: func(path string) (io.ReaderAt, int64, func() error, error) {
			f, err := s.cli.Open(path)
			if err != nil {
				return nil, 0, nil, fmt.Errorf("open %s: %w", path, err)
			}
			fi, err := f.Stat()
			if err != nil {
				f.Close()
				return nil, 0, nil, err
			}
			return f, fi.Size(), f.Close, nil
		},
		list: func(pattern string) ([]match, error) {
			paths, err := s.cli.Glob(pattern)
			if err != nil {
				return nil, err
			}
			var out []match
			for _, p := range paths {
				fi, err := s.cli.Stat(p)
				if err != nil || fi.IsDir() {
					continue
				}
				out = append(out, match{p, fi.ModTime()})
			}
			return out, nil
		},
	}
}
