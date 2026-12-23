package tools

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lcleveland/ninjaone-mcp/internal/config"
)

func allow(caps ...string) *config.Config {
	c := &config.Config{Allow: map[string]bool{}}
	for _, n := range caps {
		c.Allow[n] = true
	}
	return c
}

func actionsOf(t *testing.T, cs sessionT, tool string) []string {
	t.Helper()
	tl := toolNames(t, cs)[tool]
	if tl == nil {
		t.Fatalf("%s not registered", tool)
	}
	b, _ := json.Marshal(tl.InputSchema)
	var s struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	json.Unmarshal(b, &s)
	return s.Properties["action"].Enum
}

func TestCapabilityGatesSchema(t *testing.T) {
	off := session(t, nil, nil)
	if toolNames(t, off)["ninjaone_ticket_write"] != nil {
		t.Error("tickets off but ninjaone_ticket_write registered")
	}
	on := session(t, allow("tickets"), nil)
	a := actionsOf(t, on, "ninjaone_ticket_write")
	if !slices.Equal(a, []string{"create", "update", "comment"}) {
		t.Errorf("tickets on but write schema has %v", a)
	}
	if a := actionsOf(t, on, "ninjaone_ticket"); slices.Contains(a, "create") {
		t.Errorf("read tool has writes: %v", a)
	}
	if tl := toolNames(t, on); tl["ninjaone_ticket_write"].Annotations.ReadOnlyHint || !tl["ninjaone_ticket"].Annotations.ReadOnlyHint {
		t.Error("read/write split mis-annotated")
	}
	// Only its own capability: custom field writes stay hidden.
	if toolNames(t, on)["ninjaone_custom_field_write"] != nil {
		t.Error("custom-fields leaked")
	}
	// Called anyway, a hidden action is refused.
	_, isErr, text := call(t, off, "ninjaone_ticket", map[string]any{"action": "create", "body": map[string]any{}, "reason": "x"})
	if !isErr || !(strings.Contains(text, "not available") || strings.Contains(text, "enum")) {
		t.Errorf("hidden action: %v %s", isErr, text)
	}
}

func TestWriteHandlerChecksCapabilityItself(t *testing.T) {
	d := Deps{Config: allow(), Log: slog.New(slog.DiscardHandler)}
	v := View{Action: "x", Capability: "scripts", Method: "POST", Path: "/v2/x"}
	if _, err := d.write(context.Background(), "t", v, Input{Reason: "r"}); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("err = %v", err)
	}
}

func TestReasonBulkRequireAndAudit(t *testing.T) {
	var log strings.Builder
	var got []string
	cs := sessionLog(t, allow("tickets", "documentation", "custom-fields"), slog.New(slog.NewTextHandler(&log, nil)),
		func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Method+" "+r.URL.Path)
			w.Header().Set("x-nj-request-id", "req-77")
			w.WriteHeader(http.StatusNoContent)
		})

	_, isErr, text := call(t, cs, "ninjaone_custom_field_write", map[string]any{"action": "set_device", "id": 4, "body": map[string]any{"owner": "ops"}})
	if !isErr || !strings.Contains(text, "reason is required") {
		t.Errorf("no reason: %s", text)
	}

	out, isErr, text := call(t, cs, "ninjaone_custom_field_write", map[string]any{"action": "set_device", "id": 4, "body": map[string]any{"owner": "ops"}, "reason": "ticket 123"})
	if isErr || out["request_id"] != "req-77" || got[len(got)-1] != "PATCH /v2/device/4/custom-fields" {
		t.Fatalf("set_device: %v %s %v", out, text, got)
	}
	if l := log.String(); !strings.Contains(l, "ninjaone write") || !strings.Contains(l, "request_id=req-77") || !strings.Contains(l, `reason="ticket 123"`) {
		t.Errorf("audit log: %s", l)
	}

	ids := make([]any, 51)
	for i := range ids {
		ids[i] = i
	}
	_, isErr, text = call(t, cs, "ninjaone_document_write", map[string]any{"action": "archive", "body": ids, "reason": "cleanup"})
	if !isErr || !strings.Contains(text, "exceeds the limit of 50") {
		t.Errorf("bulk cap: %s", text)
	}
	_, isErr, text = call(t, cs, "ninjaone_custom_field_write", map[string]any{"action": "set_device", "id": 4, "body": []any{map[string]any{}}, "reason": "x"})
	if !isErr || !strings.Contains(text, "not a list") {
		t.Errorf("list to single-record write: %s", text)
	}

	_, isErr, text = call(t, cs, "ninjaone_ticket_write", map[string]any{"action": "update", "id": 9, "body": map[string]any{"status": "OPEN"}, "reason": "x"})
	if !isErr || !strings.Contains(text, "needs version") {
		t.Errorf("update without version: %s", text)
	}
}

func TestCommentIsMultipart(t *testing.T) {
	var ct, part string
	cs := session(t, allow("tickets"), func(w http.ResponseWriter, r *http.Request) {
		ct = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			part = r.MultipartForm.Value["comment"][0]
		}
		w.WriteHeader(http.StatusNoContent)
	})
	_, isErr, text := call(t, cs, "ninjaone_ticket_write", map[string]any{"action": "comment", "id": 9, "body": map[string]any{"public": false, "body": "checked"}, "reason": "triage"})
	if isErr || !strings.HasPrefix(ct, "multipart/form-data") || !strings.Contains(part, `"body":"checked"`) {
		t.Errorf("comment: %s ct=%s part=%s", text, ct, part)
	}
}

// Global custom field values and definitions are never writable.
func TestNeverExposedWritesAbsent(t *testing.T) {
	all := allow(config.Capabilities...)
	d := Deps{Config: all}
	for _, tl := range Tools() {
		for _, v := range d.views(tl) {
			if !v.write() {
				continue
			}
			for _, bad := range []string{"/v2/system/custom-fields", "/v2/custom-fields", "/v2/webhook", "/v2/user/technician", "/v2/user/role", "/v2/billing", "/v2/policies", "generate-installer"} {
				if strings.HasPrefix(v.Path, bad) || strings.Contains(v.Path, bad) {
					t.Errorf("%s.%s writes never-exposed %s", tl.Name, v.Action, v.Path)
				}
			}
		}
	}
	// The read of global values stays available.
	cs := session(t, all, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{}`) })
	if a := actionsOf(t, cs, "ninjaone_custom_field"); !slices.Contains(a, "global") || slices.Contains(a, "set_global") {
		t.Errorf("actions = %v", a)
	}
}

func TestTagActions(t *testing.T) {
	var got []string
	cs := session(t, allow("documentation"), func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		jsonOK(w, `{"tags":[{"id":4,"name":"Kiosk","targetsCount":3,"createdBy":{"id":1}}]}`)
	})
	out, isErr, text := call(t, cs, "ninjaone_tag", map[string]any{"action": "list"})
	if item := out["results"].([]any)[0].(map[string]any); isErr || item["name"] != "Kiosk" || item["createdBy"] != nil {
		t.Fatalf("list: %s %v", text, out)
	}
	call(t, cs, "ninjaone_tag_write", map[string]any{"action": "set_device", "id": 8, "body": map[string]any{"tagIds": []int{4}}, "reason": "r"})
	call(t, cs, "ninjaone_tag_write", map[string]any{"action": "delete", "id": 4, "reason": "r"})
	if got[1] != `PUT /v2/tag/device/8 {"tagIds":[4]}` || got[2] != "DELETE /v2/tag/4 " {
		t.Errorf("writes: %q", got)
	}
	if _, isErr, text = call(t, cs, "ninjaone_tag_write", map[string]any{"action": "merge", "body": map[string]any{"tagIds": []int{1, 2}}, "reason": "r"}); !isErr || !strings.Contains(text, "mergeMethod") {
		t.Errorf("merge without mergeMethod: %s", text)
	}
	if a := actionsOf(t, session(t, nil, nil), "ninjaone_tag"); !slices.Equal(a, []string{"list"}) {
		t.Errorf("read-only tag tool: %v", a)
	}
}

// Clients allow every tool and ask before *_write ones, so with every
// capability on, a tool that can write must end in _write and every other
// tool must be read-only.
func TestOnlyWriteToolsCanWrite(t *testing.T) {
	cs := session(t, allow(config.Capabilities...), nil)
	writers := map[string]bool{"ninjaone_api_write": true}
	for _, tl := range Tools() {
		if slices.ContainsFunc(tl.Views, View.write) {
			writers[tl.Name+"_write"] = true
		}
	}
	tools := toolNames(t, cs)
	for name, tl := range tools {
		isWrite := strings.HasSuffix(name, "_write")
		if !isWrite && !tl.Annotations.ReadOnlyHint {
			t.Errorf("%s is not read-only but does not end in _write", name)
		}
		if isWrite && (tl.Annotations.ReadOnlyHint || !writers[name]) {
			t.Errorf("%s ends in _write but has no write action", name)
		}
	}
	var reads []string
	for name := range tools {
		if !strings.HasSuffix(name, "_write") {
			reads = append(reads, name)
		}
	}
	checkReadTools(t, reads)
	for name := range writers {
		if tools[name] == nil {
			t.Errorf("%s not registered with every capability on", name)
		}
	}
	for _, tl := range Tools() {
		if a := tools[tl.Name]; a != nil {
			for _, v := range tl.Views {
				if v.write() && slices.Contains(actionsOf(t, cs, tl.Name), v.Action) {
					t.Errorf("%s offers write action %s", tl.Name, v.Action)
				}
			}
		}
	}
}
