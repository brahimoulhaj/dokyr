package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// kind is what a tool does, which sets its annotations and who sees it.
type kind int

const (
	kindRead   kind = iota // GET only: listed for everyone
	kindWrite              // creates or changes: not listed for read-only access
	kindDelete             // removes: listed for admins with write access only
	kindAny                // api_request: whatever the request is, checked by the API
)

// toolDef is a tool of any input type, so the catalog can be one list.
type toolDef interface {
	allowed(Access) bool
	register(srv *mcp.Server, c Caller, a Access)
}

// tool turns its input into one API request and answers what the API said.
type tool[In any] struct {
	name        string
	title       string
	description string
	kind        kind
	idempotent  bool // repeating the call with the same input changes nothing more
	build       func(In) (Request, error)
	// render shapes a successful answer; nil sends the JSON as it came.
	render func(In, Response) *mcp.CallToolResult
}

func (t tool[In]) allowed(a Access) bool {
	switch t.kind {
	case kindWrite:
		return !a.ReadOnly
	case kindDelete:
		return !a.ReadOnly && a.Admin
	default:
		return true
	}
}

func (t tool[In]) register(srv *mcp.Server, c Caller, a Access) {
	readOnly := t.kind == kindRead || (t.kind == kindAny && a.ReadOnly)
	annotations := &mcp.ToolAnnotations{
		Title:          t.title,
		ReadOnlyHint:   readOnly,
		IdempotentHint: readOnly || t.idempotent,
		OpenWorldHint:  ptr(false), // only the panel's own state
	}
	if !readOnly {
		annotations.DestructiveHint = ptr(t.kind != kindWrite)
	}
	description := t.description
	if t.kind == kindAny && a.ReadOnly {
		description += " This connection is read only: only GET requests are allowed."
	}
	mcp.AddTool(srv, &mcp.Tool{Name: t.name, Title: t.title, Description: description, Annotations: annotations},
		func(ctx context.Context, call *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			req, err := t.build(in)
			if err != nil {
				return failure(err.Error()), nil, nil
			}
			if a.ReadOnly && req.Method != http.MethodGet {
				return failure("this connection is read only; ask the user to reconnect with write access"), nil, nil
			}
			var who *auth.TokenInfo
			if call.Extra != nil {
				who = call.Extra.TokenInfo
			}
			req.Tool = t.name
			res := c.Call(ctx, who, req)
			if res.Status >= 400 {
				return apiFailure(res), nil, nil
			}
			if t.render != nil {
				return t.render(in, res), nil, nil
			}
			return jsonResult(res), nil, nil
		})
}

// maxText bounds what one answer puts in the model's context.
const maxText = 200_000

// jsonResult sends the API's answer as text, and as structured content when it is a
// JSON object (the only shape structured content may take).
func jsonResult(res Response) *mcp.CallToolResult {
	body := res.Body
	if len(body) == 0 || res.Status == http.StatusNoContent {
		return text("done")
	}
	out := text(clip(string(body)))
	var obj map[string]any
	if strings.HasPrefix(res.ContentType, "application/json") && len(body) <= maxText && json.Unmarshal(body, &obj) == nil {
		out.StructuredContent = obj
	}
	return out
}

func apiFailure(res Response) *mcp.CallToolResult {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(res.Body, &e) == nil && e.Error.Code != "" {
		return failure(fmt.Sprintf("%d %s: %s", res.Status, e.Error.Code, e.Error.Message))
	}
	return failure(fmt.Sprintf("%d %s", res.Status, clip(strings.TrimSpace(string(res.Body)))))
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

// failure is an error the model reads and may act on, not a protocol error.
func failure(msg string) *mcp.CallToolResult {
	out := text(msg)
	out.IsError = true
	return out
}

func clip(s string) string {
	if len(s) <= maxText {
		return s
	}
	cut := maxText
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n… (cut: the answer is longer than " + fmt.Sprint(maxText) + " bytes)"
}

func ptr[T any](v T) *T { return &v }

// path joins an API path, escaping each ID; an empty ID is the caller's mistake.
func path(format string, ids ...string) (string, error) {
	args := make([]any, len(ids))
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return "", errors.New("an ID is missing; list the resources first to find it")
		}
		args[i] = url.PathEscape(id)
	}
	return fmt.Sprintf(format, args...), nil
}

func get(format string, ids ...string) (Request, error) {
	p, err := path(format, ids...)
	return Request{Method: http.MethodGet, Path: p}, err
}

func send(method string, body any, format string, ids ...string) (Request, error) {
	p, err := path(format, ids...)
	return Request{Method: method, Path: p, Body: body}, err
}
