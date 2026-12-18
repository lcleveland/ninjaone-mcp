package tools

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeAsker struct {
	caps   *mcp.ClientCapabilities
	action string
	err    error
	asked  int
}

func (f *fakeAsker) InitializeParams() *mcp.InitializeParams {
	return &mcp.InitializeParams{Capabilities: f.caps}
}

func (f *fakeAsker) Elicit(context.Context, *mcp.ElicitParams) (*mcp.ElicitResult, error) {
	f.asked++
	return &mcp.ElicitResult{Action: f.action}, f.err
}

func TestAskUser(t *testing.T) {
	elicit := &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{}}
	for _, c := range []struct {
		name  string
		f     *fakeAsker
		ok    bool
		asked int
	}{
		{"no elicitation: old behaviour", &fakeAsker{caps: &mcp.ClientCapabilities{}}, true, 0},
		{"accepted", &fakeAsker{caps: elicit, action: "accept"}, true, 1},
		{"declined", &fakeAsker{caps: elicit, action: "decline"}, false, 1},
		{"cancelled", &fakeAsker{caps: elicit, action: "cancel"}, false, 1},
		{"ask failed: blocked", &fakeAsker{caps: elicit, err: errors.New("boom")}, false, 1},
	} {
		ctx := context.WithValue(context.Background(), sessionKey{}, asker(c.f))
		err := askUser(ctx, "m")
		if (err == nil) != c.ok || c.f.asked != c.asked {
			t.Errorf("%s: err=%v asked=%d", c.name, err, c.f.asked)
		}
	}
	if err := askUser(context.Background(), "m"); err != nil {
		t.Errorf("no session: %v", err)
	}
}

func TestDisruptiveWriteAsksUser(t *testing.T) {
	d := Deps{Config: allow("device-actions"), Log: slog.New(slog.DiscardHandler)} // no Client: the ask comes before any call
	v := View{Action: "reboot", Method: "POST", Path: "/v2/device/{id}/reboot/NORMAL", Capability: "device-actions", Dispatch: true, Destructive: true}
	f := &fakeAsker{caps: &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{}}, action: "decline"}
	ctx := context.WithValue(context.Background(), sessionKey{}, asker(f))
	_, err := d.write(ctx, "ninjaone_device_action", v, Input{ID: "5", Reason: "r"})
	if err == nil || !strings.Contains(err.Error(), "did not approve") || f.asked != 1 {
		t.Fatalf("err=%v asked=%d", err, f.asked)
	}
}
