package powerdns

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"app/internal/executor"
)

type Operation struct {
	ID         string     `json:"id"`
	Enable     bool       `json:"enable"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type LogLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

func (s *Server) snapshotLocked() Status {
	st := Status{Local: s.local, Step: s.step, Error: s.failure}
	if s.op.ID != "" {
		op := s.op
		st.Operation = &op
	}
	return st
}

func (s *Server) appendLocked(text string) {
	if len(s.lines) >= 500 {
		s.lines = s.lines[1:]
	}
	s.lines = append(s.lines, LogLine{time.Now().UTC(), text})
}

func (s *Server) progress(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.step == "" || s.step == text {
		return
	}
	s.step = text
	s.appendLocked(text)
}

func (s *Server) pullProgress(p executor.PullProgress) {
	text := strings.TrimSpace(p.Layer + " " + p.Status)
	if p.Total > 0 {
		percent := int(100 * float64(p.Current) / float64(p.Total))
		if percent%10 != 0 {
			return
		}
		text += fmt.Sprintf(" %d%%", percent)
	}
	if text != "" {
		s.progress(text)
	}
}

func (s *Server) ProvisioningLog(id string) []LogLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || id != s.op.ID {
		return nil
	}
	return append([]LogLine(nil), s.lines...)
}

func (s *Server) ContainerLog(ctx context.Context) ([]LogLine, error) {
	c, err := s.inspect(ctx)
	if err != nil {
		return nil, err
	}
	lines := []LogLine{}
	if c.ID == "" {
		return lines, nil
	}
	key, err := os.ReadFile(s.keyPath)
	if err != nil {
		return nil, err
	}
	err = s.ex.Logs(ctx, c.ID, executor.LogOptions{Tail: 200}, func(line executor.LogLine) {
		text := line.Text
		if len(key) > 0 {
			text = strings.ReplaceAll(text, string(key), "[redacted]")
		}
		lines = append(lines, LogLine{line.Time, text})
	})
	return lines, err
}
