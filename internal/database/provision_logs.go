package database

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"app/internal/executor"
)

func (s *Service) provisionLog(id string) string {
	return filepath.Join(s.ProvisionLogDir, id+".jsonl")
}

func (s *Service) openProvisionLog(id string) (*os.File, error) {
	if err := os.MkdirAll(s.ProvisionLogDir, 0o700); err != nil {
		return nil, err
	}
	return os.OpenFile(s.provisionLog(id), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

func (s *Service) ProvisionLogs(id string) ([]executor.LogLine, error) {
	lines := []executor.LogLine{}
	if s.ProvisionLogDir == "" {
		return lines, nil
	}
	file, err := os.Open(s.provisionLog(id))
	if errors.Is(err, os.ErrNotExist) {
		return lines, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var line executor.LogLine
		if json.Unmarshal(scanner.Bytes(), &line) == nil {
			lines = append(lines, line)
			if len(lines) > 200 {
				lines = lines[1:]
			}
		}
	}
	return lines, scanner.Err()
}
