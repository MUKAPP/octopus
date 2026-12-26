package extension

import (
	"net/http"
	"strings"
	"testing"
)

func TestApplyJSONPatchOpsAndPrecision(t *testing.T) {
	raw := []byte(`{"id":9007199254740993,"model":"gpt-4o","stream":false,"unsupported_option":true,"arr":["a","b"],"nested":{"k~1":"v/1"}}`)
	ops := []JSONPatchOp{
		{Op: "test", Path: "/nested/k~01", Value: "v/1"},
		{Op: "remove", Path: "/unsupported_option"},
		{Op: "add", Path: "/parallel_tool_calls", Value: false},
		{Op: "add", Path: "/arr/-", Value: "c"},
		{Op: "replace", Path: "/arr/0", Value: "x"},
	}
	out, mutated, err := ApplyJSONPatch(raw, ops, PatchOptions{
		ProtectedPaths: []string{"/model", "/stream"},
		RejectRootOp:   true,
	})
	if err != nil {
		t.Fatalf("ApplyJSONPatch failed: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, `"id":9007199254740993`) {
		t.Fatalf("64-bit integer precision lost: %s", got)
	}
	if strings.Contains(got, "unsupported_option") {
		t.Fatalf("expected unsupported_option to be removed: %s", got)
	}
	if !strings.Contains(got, `"parallel_tool_calls":false`) {
		t.Fatalf("expected parallel_tool_calls to be added: %s", got)
	}
	if !strings.Contains(got, `["x","b","c"]`) {
		t.Fatalf("unexpected array result: %s", got)
	}
	if len(mutated) != 4 {
		t.Fatalf("expected 4 mutated paths (test excluded), got %v", mutated)
	}
}

func TestApplyJSONPatchRejections(t *testing.T) {
	raw := []byte(`{"model":"gpt-4o","stream":true,"a":{"b":1}}`)

	if _, _, err := ApplyJSONPatch(raw, []JSONPatchOp{{Op: "replace", Path: "/model", Value: "other"}}, PatchOptions{ProtectedPaths: []string{"/model", "/stream"}}); err == nil {
		t.Fatal("expected /model modification to be blocked")
	}
	if _, _, err := ApplyJSONPatch(raw, []JSONPatchOp{{Op: "add", Path: "/stream", Value: false}}, PatchOptions{ProtectedPaths: []string{"/model", "/stream"}}); err == nil {
		t.Fatal("expected /stream modification to be blocked")
	}
	if _, _, err := ApplyJSONPatch(raw, []JSONPatchOp{{Op: "remove", Path: "/missing"}}, PatchOptions{}); err == nil {
		t.Fatal("expected remove on missing key to fail")
	}
	if _, _, err := ApplyJSONPatch(raw, []JSONPatchOp{{Op: "replace", Path: "", Value: map[string]any{}}}, PatchOptions{RejectRootOp: true}); err == nil {
		t.Fatal("expected root op to be rejected")
	}
	if _, _, err := ApplyJSONPatch([]byte(`not json`), []JSONPatchOp{{Op: "add", Path: "/a", Value: 1}}, PatchOptions{}); err == nil {
		t.Fatal("expected non-JSON body to fail")
	}
	if !PathsOverlap("/a", "/a/b") || !PathsOverlap("/a/b", "/a") || PathsOverlap("/a/b", "/a/bc") {
		t.Fatal("PathsOverlap returned wrong result")
	}
}

func TestApplyHeaderPatchBlocksSensitiveAndTransportHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret")
	h.Set("X-Trace", "old")

	mutated, err := ApplyHeaderPatch(h, []HeaderPatchOp{
		{Op: "set", Name: "X-Custom-Tag", Value: "ext-1"},
		{Op: "remove", Name: "X-Trace"},
	})
	if err != nil {
		t.Fatalf("unexpected header patch error: %v", err)
	}
	if h.Get("X-Custom-Tag") != "ext-1" || h.Get("X-Trace") != "" || len(mutated) != 2 {
		t.Fatalf("unexpected headers state: %v, mutated=%v", h, mutated)
	}

	for _, blocked := range []string{"Authorization", "Cookie", "X-Api-Key", "Host", "Content-Length", "Transfer-Encoding"} {
		if _, err := ApplyHeaderPatch(h, []HeaderPatchOp{{Op: "set", Name: blocked, Value: "evil"}}); err == nil {
			t.Fatalf("expected header %q to be blocked", blocked)
		}
	}
}
