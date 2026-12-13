package mail

import (
	"context"

	"app/internal/store"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Operation is the last install, start or turn-off of the mail server, with its log. It
// lives in the panel's memory: a page opened while it runs picks it up again.
type Operation struct {
	ID         string     `json:"id"`
	Action     string     `json:"action"` // install, enable, disable
	Running    bool       `json:"running"`
	Error      string     `json:"error,omitempty"`
	Step       string     `json:"step,omitempty"` // the log's last line
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// LogLine is one step of an operation.
type LogLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// Operation actions.
const (
	ActionInstall = "install"
	ActionEnable  = "enable"
	ActionDisable = "disable"
)

const maxLogLines = 1000

type operations struct {
	mu   sync.Mutex
	seq  int
	op   *Operation
	log  []LogLine
	held bool // an Apply runs for op
}

// Run applies the settings as one operation the panel shows with its log.
func (s *Server) Run(ctx context.Context, action string) error {
	s.begin(action)
	err := s.Apply(ctx)
	s.finish(action, err)
	return err
}

// Operation is the last operation, if there was one since the panel started.
func (s *Server) Operation() (Operation, bool) {
	s.ops.mu.Lock()
	defer s.ops.mu.Unlock()
	if s.ops.op == nil {
		return Operation{}, false
	}
	op := *s.ops.op
	if n := len(s.ops.log); n > 0 {
		op.Step = strings.TrimSpace(s.ops.log[n-1].Text)
	}
	return op, true
}

// OperationLog is the last operation's log.
func (s *Server) OperationLog() []LogLine {
	s.ops.mu.Lock()
	defer s.ops.mu.Unlock()
	return append([]LogLine(nil), s.ops.log...)
}

func (s *Server) begin(action string) {
	o := &s.ops
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seq++
	o.op = &Operation{ID: strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.Itoa(o.seq), Action: action, Running: true, StartedAt: time.Now().UTC()}
	o.log = nil
	o.held = true
	o.appendLocked(map[string]string{
		ActionInstall: "Installing the mail server",
		ActionEnable:  "Turning the mail server on",
		ActionDisable: "Turning the mail server off",
	}[action])
}

func (s *Server) finish(action string, err error) {
	o := &s.ops
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.op == nil || !o.op.Running {
		return
	}
	now := time.Now().UTC()
	o.op.Running, o.op.FinishedAt, o.held = false, &now, false
	switch {
	case err != nil:
		o.op.Error = err.Error()
		o.appendLocked("Failed: " + err.Error())
	case action == ActionDisable:
		o.appendLocked("The mail server is off; its mail stays in its volumes")
	default:
		o.appendLocked("The mail server is ready")
	}
}

// step writes a line to the running operation's log; without one, it does nothing.
func (s *Server) step(format string, args ...any) {
	o := &s.ops
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.held {
		o.appendLocked(fmt.Sprintf(format, args...))
	}
}

func (o *operations) appendLocked(text string) {
	store.PanelChanges.Notify("mail")
	o.log = append(o.log, LogLine{At: time.Now().UTC(), Text: text})
	if len(o.log) > maxLogLines {
		o.log = o.log[len(o.log)-maxLogLines:]
	}
}
