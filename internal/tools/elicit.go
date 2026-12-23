package tools

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type requestKey struct{}

func withSession(ctx context.Context, req *mcp.CallToolRequest) context.Context {
	if req == nil || req.Session == nil || req.Params == nil {
		return ctx
	}
	return context.WithValue(ctx, requestKey{}, req)
}

// errNeedsApproval asks the client to show the person a prompt and retry the
// call with their answer and the state (MCP multi round-trip; the SDK sends
// the prompt itself for clients on older protocol versions).
type errNeedsApproval struct {
	prompt *mcp.ElicitParams
	state  string
}

func (errNeedsApproval) Error() string { return "waiting for the user's approval" }

// approvalResult turns errNeedsApproval into the input-required result.
func approvalResult(err error) (*mcp.CallToolResult, bool) {
	var na errNeedsApproval
	if !errors.As(err, &na) {
		return nil, false
	}
	return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{"approve": na.prompt}, RequestState: na.state}, true
}

// askUser has the person, not the model, approve a disruptive device action.
// A client without elicitation gets the old behaviour (reason + confirm only).
// An approval counts only for the exact call it was asked for, and only once:
// the request state binds it to the tool and its canonical arguments. If the
// person ticks "batch", the same call on other devices (only id and confirm
// differ) goes ahead without asking for approvalTTL.
func askUser(ctx context.Context, msg string) error {
	req, _ := ctx.Value(requestKey{}).(*mcp.CallToolRequest)
	if req == nil {
		return nil
	}
	if p := req.Session.InitializeParams(); p == nil || p.Capabilities == nil || p.Capabilities.Elicitation == nil {
		return nil
	}
	binding, err := callBinding(req)
	if err != nil {
		return err
	}
	batch, err := batchBinding(req)
	if err != nil {
		return err
	}
	resp, answered := req.Params.InputResponses["approve"]
	if !answered && req.Params.RequestState == "" {
		if approvals.batched(batch) {
			return nil
		}
		return errNeedsApproval{&mcp.ElicitParams{Mode: "form", Message: msg,
			RequestedSchema: map[string]any{"type": "object", "properties": map[string]any{
				"batch": map[string]any{"type": "boolean", "default": false, "title": "Apply to the rest of this batch",
					"description": "For 10 minutes, the same action, reason and settings on other devices run without asking"},
			}}}, approvals.issue(binding)}
	}
	if err := approvals.redeem(req.Params.RequestState, binding); err != nil {
		return err
	}
	if r, ok := resp.(*mcp.ElicitResult); ok && r.Action == "accept" {
		if r.Content["batch"] == true {
			approvals.grant(batch)
		}
		return nil
	}
	action := "no answer"
	if r, ok := resp.(*mcp.ElicitResult); ok {
		action = r.Action
	}
	return errors.New("the user did not approve this action (" + action + "); nothing was sent")
}

// callBinding is the tool name plus its arguments in canonical JSON (sorted
// keys, numbers as sent), so any change to id, body, query or reason differs.
func callBinding(req *mcp.CallToolRequest) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
	d.UseNumber()
	var args any
	if err := d.Decode(&args); err != nil {
		return nil, errors.New("arguments are not valid JSON")
	}
	return json.Marshal([]any{req.Params.Name, args})
}

// batchBinding is callBinding without the per-device id and confirm.
func batchBinding(req *mcp.CallToolRequest) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
	d.UseNumber()
	var args map[string]any
	if err := d.Decode(&args); err != nil {
		return nil, errors.New("arguments are not a JSON object")
	}
	delete(args, "id")
	delete(args, "confirm")
	return json.Marshal([]any{req.Params.Name, args})
}

const approvalTTL = 10 * time.Minute

// approvalStore issues and redeems single-use approval states:
// base64(nonce|expiry).base64(HMAC(key, nonce|expiry|binding)).
type approvalStore struct {
	key  []byte
	now  func() time.Time
	mu   sync.Mutex
	used map[string]time.Time // nonce -> expiry; pruned once expired
	// batch-approved bindings -> expiry
	batches map[string]time.Time
}

var approvals = newApprovalStore()

func newApprovalStore() *approvalStore {
	k := make([]byte, 32)
	rand.Read(k) // never fails (crypto/rand panics instead)
	return &approvalStore{key: k, now: time.Now, used: map[string]time.Time{}, batches: map[string]time.Time{}}
}

func (s *approvalStore) grant(batch []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.batches[string(batch)] = s.now().Add(approvalTTL)
}

func (s *approvalStore) batched(batch []byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.batches[string(batch)])
}

func (s *approvalStore) mac(head, binding []byte) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write(head)
	m.Write(binding)
	return m.Sum(nil)
}

func (s *approvalStore) issue(binding []byte) string {
	head := make([]byte, 24)
	rand.Read(head[:16])
	binary.BigEndian.PutUint64(head[16:], uint64(s.now().Add(approvalTTL).Unix()))
	enc := base64.RawURLEncoding
	return enc.EncodeToString(head) + "." + enc.EncodeToString(s.mac(head, binding))
}

var errApprovalMismatch = errors.New("this approval was not given for this exact call (changed arguments, reused or expired); nothing was sent. Call again to ask the user")

func (s *approvalStore) redeem(state string, binding []byte) error {
	enc := base64.RawURLEncoding
	h, m, ok := strings.Cut(state, ".")
	head, err1 := enc.DecodeString(h)
	sum, err2 := enc.DecodeString(m)
	if !ok || err1 != nil || err2 != nil || len(head) != 24 || !hmac.Equal(sum, s.mac(head, binding)) {
		return errApprovalMismatch
	}
	exp := time.Unix(int64(binary.BigEndian.Uint64(head[16:])), 0)
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for n, e := range s.used {
		if now.After(e) {
			delete(s.used, n)
		}
	}
	nonce := string(head[:16])
	if now.After(exp) || !s.used[nonce].IsZero() {
		return errApprovalMismatch
	}
	s.used[nonce] = exp
	return nil
}
