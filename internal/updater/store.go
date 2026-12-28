package updater

import "runtime"

// Store owns the user config file path.
type Store struct {
	path string
}

// OpenStore resolves the user config path without reading the file.
func OpenStore() (*Store, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	return NewStore(path), nil
}

// NewStore returns a store for path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Path returns the config file path.
func (s *Store) Path() string {
	return s.path
}

// Validate loads and validates the user config.
func (s *Store) Validate() error {
	_, err := loadUserDoc(s.path)
	return err
}

// Load returns the effective sections for the current OS.
func (s *Store) Load() ([]Section, error) {
	return loadFor(runtime.GOOS, s.path)
}

// Catalog returns every catalog entry for the current OS.
func (s *Store) Catalog() ([]ListEntry, error) {
	return catalogFor(runtime.GOOS, s.path)
}
