package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

type Store[T any] struct {
	path     string
	clone    func(T) T
	writes   sync.Mutex
	current  atomic.Pointer[T]
	readable bool
	syncDir  func(string) error
}

func Load[T any](
	path string,
	defaults T,
	clone func(T) T,
	migrations ...func([]byte, *T) error,
) (*Store[T], error) {
	if clone == nil {
		clone = func(v T) T { return v }
	}
	s := &Store[T]{
		path:     path,
		clone:    clone,
		readable: true,
		syncDir:  syncDirectory,
	}
	s.publish(clone(defaults))
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		s.readable = false
		return s, fmt.Errorf("config: %s: %w", path, err)
	}
	cfg := clone(defaults)
	if err = json.Unmarshal(data, &cfg); err != nil {
		s.readable = false
		return s, fmt.Errorf("config: %s: %w", path, err)
	}
	for _, migrate := range migrations {
		if err := migrate(data, &cfg); err != nil {
			s.readable = false
			return s, fmt.Errorf("config: %s: %w", path, err)
		}
	}
	s.publish(cfg)
	return s, nil
}

// Get is the saved value, shared with every reader: its lists and maps are read-only.
func (s *Store[T]) Get() T { return *s.current.Load() }

func (s *Store[T]) publish(cfg T) { s.current.Store(&cfg) }

func (s *Store[T]) changed(change func(*T)) T {
	cfg := s.clone(s.Get())
	change(&cfg)
	return s.clone(cfg)
}

func (s *Store[T]) Runtime(change func(*T)) {
	s.writes.Lock()
	defer s.writes.Unlock()
	s.publish(s.changed(change))
}

func (s *Store[T]) Update(change func(*T)) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	if !s.readable {
		return fmt.Errorf("config: not writing over %s, which could not be read", s.path)
	}
	cfg := s.changed(change)
	return s.write(cfg, func() { s.publish(cfg) })
}

func (s *Store[T]) write(cfg T, publish func()) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(s.path)+".*")
	if err != nil {
		return fmt.Errorf("config: %s: %w", s.path, err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err = f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, s.path); err != nil {
		return err
	}
	publish()
	if err = s.syncDir(dir); err != nil {
		return fmt.Errorf("config: syncing %s: %w", dir, err)
	}
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
