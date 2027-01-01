package memory

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/atrest"
	"github.com/herald-email/herald-mail-app/internal/datakey"
)

func (s *FileStore) storeKey(create bool) ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("memory store is nil")
	}
	return datakey.Key("memory-store", s.root, create)
}

func (s *FileStore) sealStoreFile(name string, plain []byte, create bool) ([]byte, error) {
	key, err := s.storeKey(create)
	if err != nil {
		return nil, err
	}
	return atrest.Seal(key, []byte(filepath.ToSlash(name)), plain)
}

func (s *FileStore) openStoreFile(name string, data []byte) ([]byte, error) {
	if !atrest.IsSealed(data) {
		return data, nil
	}
	key, err := s.storeKey(false)
	if err != nil {
		return nil, err
	}
	return atrest.Open(key, []byte(filepath.ToSlash(name)), data)
}

func (s *FileStore) sealControlLine(plain []byte) (string, error) {
	key, err := s.storeKey(true)
	if err != nil {
		return "", err
	}
	return atrest.SealLine(key, []byte(controlLogRelPath), plain)
}

func (s *FileStore) openControlLine(line string) ([]byte, error) {
	if !strings.HasPrefix(strings.TrimSpace(line), "HERALD1.") {
		return []byte(line), nil
	}
	key, err := s.storeKey(false)
	if err != nil {
		return nil, err
	}
	return atrest.OpenLine(key, []byte(controlLogRelPath), line)
}
