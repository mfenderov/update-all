package updater

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// saveUserDoc validates doc, encodes it as canonical YAML, and writes it
// atomically to path, following a symlink to its target when present.
func saveUserDoc(path string, doc ConfigDoc) error {
	if err := validateUserDoc(doc); err != nil {
		return wrapConfigError(path, err)
	}
	data, err := encodeConfigDoc(doc)
	if err != nil {
		return fmt.Errorf("encode config %s: %w", path, err)
	}
	if err := writeConfigData(path, data); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

// encodeConfigDoc encodes doc as canonical 2-space indented YAML.
func encodeConfigDoc(doc ConfigDoc) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeConfigData writes data atomically to path, resolving a symlink target
// and creating parent directories.
func writeConfigData(path string, data []byte) error {
	target, err := resolveWriteTarget(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return writeAtomic(dir, target, data)
}

func resolveWriteTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	return resolveSymlink(path)
}

func resolveSymlink(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", errors.New("dangling symlink")
	}
	if err != nil {
		return "", err
	}
	return target, nil
}

func writeAtomic(dir, target string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := writeTempFile(tmp, data); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func writeTempFile(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
