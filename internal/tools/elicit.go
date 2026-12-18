package tools

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type sessionKey struct{}

// asker is the part of *mcp.ServerSession askUser needs; tests fake it.
type asker interface {
	InitializeParams() *mcp.InitializeParams
	Elicit(context.Context, *mcp.ElicitParams) (*mcp.ElicitResult, error)
}

func withSession(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	if req == nil || req.Session == nil {
		return ctx
	}
	return context.WithValue(ctx, sessionKey{}, asker(req.Session))
}

// askUser has the person, not the model, approve a disruptive device action,
// through the client's elicitation prompt. A client without elicitation
// gets the old behaviour (reason + confirm only); a client that has it but
// fails to ask blocks the action.
func askUser(ctx context.Context, msg string) error {
	s, _ := ctx.Value(sessionKey{}).(asker)
	if s == nil {
		return nil
	}
	if p := s.InitializeParams(); p == nil || p.Capabilities == nil || p.Capabilities.Elicitation == nil {
		return nil
	}
	res, err := s.Elicit(ctx, &mcp.ElicitParams{Mode: "form", Message: msg,
		RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{}}})
	if err != nil {
		return fmt.Errorf("could not ask the user to approve this action, so it was not sent: %w", err)
	}
	if res.Action != "accept" {
		return errors.New("the user did not approve this action (" + res.Action + "); nothing was sent")
	}
	return nil
}
