package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// answering is a client that answers every approval prompt with action.
func answering(action string, asked *int) *mcp.ClientOptions {
	return &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		*asked++
		return &mcp.ElicitResult{Action: action}, nil
	}}
}

func TestDisruptiveActionsAskTheUser(t *testing.T) {
	reboot := map[string]any{"action": "reboot", "id": 5, "reason": "r"}
	genericReboot := map[string]any{"method": "POST", "path": "/v2/device/5/reboot/NORMAL", "reason": "r"}
	for _, c := range []struct {
		name, tool string
		args       map[string]any
		client     func(*int) *mcp.ClientOptions // nil: no elicitation support
		sent       bool
		asked      int
	}{
		{"declined", "ninjaone_device_action_write", reboot, func(n *int) *mcp.ClientOptions { return answering("decline", n) }, false, 1},
		{"cancelled", "ninjaone_device_action_write", reboot, func(n *int) *mcp.ClientOptions { return answering("cancel", n) }, false, 1},
		{"accepted", "ninjaone_device_action_write", reboot, func(n *int) *mcp.ClientOptions { return answering("accept", n) }, true, 1},
		{"no elicitation: old behaviour", "ninjaone_device_action_write", reboot, nil, true, 0},
		// The generic tool must not be a way around the prompt.
		{"generic declined", "ninjaone_api_write", genericReboot, func(n *int) *mcp.ClientOptions { return answering("decline", n) }, false, 1},
		{"generic accepted", "ninjaone_api_write", genericReboot, func(n *int) *mcp.ClientOptions { return answering("accept", n) }, true, 1},
		// A patch scan is not destructive: no prompt, on either tool.
		{"generic scan", "ninjaone_api_write", map[string]any{"method": "POST", "path": "/v2/device/5/patch/os/scan", "reason": "r"},
			func(n *int) *mcp.ClientOptions { return answering("decline", n) }, true, 0},
	} {
		var writes []string
		var bodies []map[string]any
		asked := 0
		var co []*mcp.ClientOptions
		if c.client != nil {
			co = append(co, c.client(&asked))
		}
		cs := sessionLog(t, allow("device-actions", "device-maintenance"), nil, fakeDevice(t, &writes, &bodies), co...)
		_, isErr, text := call(t, cs, c.tool, c.args)
		if isErr == c.sent || (len(writes) > 0) != c.sent || asked != c.asked {
			t.Errorf("%s: isErr=%v writes=%v asked=%d %s", c.name, isErr, writes, asked, text)
		}
	}
}

// With the client's automatic round trip off, the test plays a client that
// tries to reuse an approval.
func TestApprovalIsBoundToTheExactCallAndSingleUse(t *testing.T) {
	var writes []string
	var bodies []map[string]any
	manual := &mcp.ClientOptions{
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) { return nil, nil },
		MultiRoundTrip:     &mcp.MultiRoundTripOptions{Disabled: true},
	}
	cs := sessionLog(t, allow("device-actions"), nil, fakeDevice(t, &writes, &bodies), manual)
	ctx := context.Background()
	accept := mcp.InputResponseMap{"approve": &mcp.ElicitResult{Action: "accept"}}
	args := map[string]any{"action": "reboot", "id": 5, "reason": "r"}
	do := func(args map[string]any, resp mcp.InputResponseMap, state string) *mcp.CallToolResult {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "ninjaone_device_action_write", Arguments: args, InputResponses: resp, RequestState: state})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	refused := func(name string, res *mcp.CallToolResult) {
		t.Helper()
		if !res.IsError || len(writes) != 0 || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "not given for this exact call") {
			t.Errorf("%s: not refused (writes %v): %+v", name, writes, res)
		}
	}

	first := do(args, nil, "")
	if !first.NeedsInput() || first.RequestState == "" || len(writes) != 0 {
		t.Fatalf("first call should ask: %+v", first)
	}
	refused("forged accept, no state", do(args, accept, ""))
	refused("changed id", do(map[string]any{"action": "reboot", "id": 6, "reason": "r"}, accept, first.RequestState))
	refused("changed action", do(map[string]any{"action": "reboot_forced", "id": 5, "reason": "r", "confirm": "FS01"}, accept, first.RequestState))
	refused("changed reason", do(map[string]any{"action": "reboot", "id": 5, "reason": "other"}, accept, first.RequestState))

	ok := do(args, accept, first.RequestState)
	if ok.IsError || len(writes) != 1 {
		t.Fatalf("matching retry should send: writes %v %+v", writes, ok)
	}
	writes = nil
	refused("replay", do(args, accept, first.RequestState))
}

func TestApprovalExpires(t *testing.T) {
	s := newApprovalStore()
	now := time.Now()
	s.now = func() time.Time { return now }
	st := s.issue([]byte("b"))
	s.now = func() time.Time { return now.Add(approvalTTL + time.Second) }
	if s.redeem(st, []byte("b")) == nil {
		t.Fatal("expired approval redeemed")
	}
}

func TestBatchApprovalCoversOtherDevicesOnly(t *testing.T) {
	var writes []string
	var bodies []map[string]any
	asked := 0
	batch := &mcp.ClientOptions{ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		asked++
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"batch": true}}, nil
	}}
	approvals = newApprovalStore()
	t.Cleanup(func() { approvals = newApprovalStore() })
	cs := sessionLog(t, allow("device-actions"), nil, fakeDevice(t, &writes, &bodies), batch)
	for _, c := range []struct {
		args  map[string]any
		asked int
	}{
		{map[string]any{"action": "reboot", "id": 5, "reason": "r"}, 1},
		{map[string]any{"action": "reboot", "id": 6, "reason": "r"}, 1},     // other device: batched
		{map[string]any{"action": "reboot", "id": 7, "reason": "other"}, 2}, // other reason: asks
	} {
		if _, isErr, text := call(t, cs, "ninjaone_device_action_write", c.args); isErr || asked != c.asked {
			t.Errorf("%v: isErr=%v asked=%d %s", c.args, isErr, asked, text)
		}
	}
	if len(writes) != 3 {
		t.Errorf("writes %v", writes)
	}
	approvals.now = func() time.Time { return time.Now().Add(approvalTTL + time.Second) }
	if approvals.batched([]byte("x")) {
		t.Error("unknown binding batched")
	}
}
