package extension

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

const (
	MaxPatchOps    = 64
	MaxJSONBytes   = 4 << 20
	MaxJSONDepth   = 32
	MaxHeaderOps   = 32
	MaxHeaderValue = 4096
)

// JSONPatchOp 定义受限 RFC 6902 操作（仅 add / replace / remove / test）。
type JSONPatchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value,omitempty"`
}

// PatchOptions 控制补丁应用时的受保护路径与大小上限。
type PatchOptions struct {
	ProtectedPaths []string
	MaxBytes       int
	RejectRootOp   bool
}

var blockedMutableHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"x-api-key":           {},
	"api-key":             {},
	"cookie":              {},
	"set-cookie":          {},
	"host":                {},
	"content-length":      {},
	"transfer-encoding":   {},
	"connection":          {},
	"content-encoding":    {},
	"te":                  {},
	"trailer":             {},
	"upgrade":             {},
}

// ParseJSONPointer 按 RFC 6901 解码 JSON Pointer 路径段。
func ParseJSONPointer(pointer string) ([]string, error) {
	if pointer == "" {
		return nil, nil
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("invalid json pointer %q: must start with '/'", pointer)
	}
	parts := strings.Split(pointer[1:], "/")
	for i, part := range parts {
		var b strings.Builder
		b.Grow(len(part))
		for j := 0; j < len(part); j++ {
			if part[j] != '~' {
				b.WriteByte(part[j])
				continue
			}
			if j+1 >= len(part) {
				return nil, fmt.Errorf("invalid escape in json pointer %q", pointer)
			}
			switch part[j+1] {
			case '0':
				b.WriteByte('~')
			case '1':
				b.WriteByte('/')
			default:
				return nil, fmt.Errorf("invalid escape ~%c in json pointer %q", part[j+1], pointer)
			}
			j++
		}
		parts[i] = b.String()
	}
	return parts, nil
}

// PathsOverlap 判断两个 RFC 6901 JSON Pointer 是否存在冲突（相同或祖先/后代关系）。
func PathsOverlap(a, b string) bool {
	if a == b || a == "" || b == "" {
		return true
	}
	pa, errA := ParseJSONPointer(a)
	pb, errB := ParseJSONPointer(b)
	if errA != nil || errB != nil {
		return true
	}
	n := min(len(pa), len(pb))
	for i := 0; i < n; i++ {
		if pa[i] != pb[i] {
			return false
		}
	}
	return true
}

func decodeJSONPreserveNumbers(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	// 拒绝尾随垃圾数据。
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("unexpected trailing JSON data")
	}
	if err := checkJSONDepth(doc, 0); err != nil {
		return nil, err
	}
	return doc, nil
}

func checkJSONDepth(v any, depth int) error {
	if depth > MaxJSONDepth {
		return fmt.Errorf("JSON nesting depth exceeds limit %d", MaxJSONDepth)
	}
	switch tv := v.(type) {
	case map[string]any:
		for _, child := range tv {
			if err := checkJSONDepth(child, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range tv {
			if err := checkJSONDepth(child, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// applyHookPatch 为实际请求、历史回放和发布试运行提供相同的阶段保护。
func applyHookPatch(hook Hook, body []byte, ops []JSONPatchOp) ([]byte, []string, error) {
	opts := PatchOptions{RejectRootOp: true}
	switch hook {
	case HookBeforeOutboundTransform, HookOnOutboundRequest:
		opts.ProtectedPaths = []string{"/model", "/stream"}
	case HookOnOutboundResponse:
		opts.ProtectedPaths = []string{"/usage", "/usageMetadata", "/message/usage", "/response/usage", "/model", "/id", "/error"}
	case HookOnStreamEvent:
		opts.ProtectedPaths = []string{"/usage", "/usageMetadata", "/message/usage", "/response/usage", "/error", "/type", "/response/id", "/response/status"}
		opts.MaxBytes = MaxStreamEventBytes
	}
	next, paths, err := ApplyJSONPatch(body, ops, opts)
	if err == nil && hook == HookOnStreamEvent {
		err = validateStreamFacts(body, next)
	}
	return next, paths, err
}

// ApplyJSONPatch 在保持整数精度和字段权限边界的前提下应用 RFC 6902 补丁。
func ApplyJSONPatch(rawJSON []byte, ops []JSONPatchOp, opts PatchOptions) ([]byte, []string, error) {
	if len(ops) == 0 {
		return rawJSON, nil, nil
	}
	if len(ops) > MaxPatchOps {
		return nil, nil, fmt.Errorf("patch op count %d exceeds limit %d", len(ops), MaxPatchOps)
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxJSONBytes
	}
	if len(rawJSON) > maxBytes {
		return nil, nil, fmt.Errorf("input JSON size %d exceeds limit %d", len(rawJSON), maxBytes)
	}

	doc, err := decodeJSONPreserveNumbers(rawJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid JSON body: %w", err)
	}

	mutated := make([]string, 0, len(ops))
	for i, op := range ops {
		kind := strings.ToLower(strings.TrimSpace(op.Op))
		if kind != "add" && kind != "replace" && kind != "remove" && kind != "test" {
			return nil, nil, fmt.Errorf("patch[%d]: unsupported op %q", i, op.Op)
		}
		tokens, err := ParseJSONPointer(op.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("patch[%d]: %w", i, err)
		}
		if kind != "test" {
			if opts.RejectRootOp && op.Path == "" {
				return nil, nil, fmt.Errorf("patch[%d]: modifying root path is not allowed", i)
			}
			for _, protected := range opts.ProtectedPaths {
				if PathsOverlap(op.Path, protected) {
					return nil, nil, fmt.Errorf("patch[%d]: path %q is protected", i, op.Path)
				}
			}
		}
		if kind == "add" || kind == "replace" {
			if err := checkJSONDepth(op.Value, len(tokens)); err != nil {
				return nil, nil, fmt.Errorf("patch[%d]: %w", i, err)
			}
		}

		switch kind {
		case "add":
			doc, err = jsonPatchAdd(doc, tokens, op.Value)
		case "replace":
			doc, err = jsonPatchReplace(doc, tokens, op.Value)
		case "remove":
			doc, err = jsonPatchRemove(doc, tokens)
		case "test":
			err = jsonPatchTest(doc, tokens, op.Value)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("patch[%d] (%s %s): %w", i, kind, op.Path, err)
		}
		if kind != "test" {
			mutated = append(mutated, op.Path)
		}
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, nil, fmt.Errorf("encode patched JSON: %w", err)
	}
	out := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	if len(out) > maxBytes {
		return nil, nil, fmt.Errorf("patched JSON size %d exceeds limit %d", len(out), maxBytes)
	}
	return out, mutated, nil
}

func resolveParent(doc any, tokens []string) (any, string, error) {
	curr := doc
	for i := 0; i < len(tokens)-1; i++ {
		tok := tokens[i]
		switch node := curr.(type) {
		case map[string]any:
			next, ok := node[tok]
			if !ok {
				return nil, "", fmt.Errorf("object key %q not found", tok)
			}
			curr = next
		case []any:
			idx, err := parseArrayIndex(tok, len(node), false)
			if err != nil {
				return nil, "", err
			}
			curr = node[idx]
		default:
			return nil, "", fmt.Errorf("cannot traverse into %T at %q", curr, tok)
		}
	}
	return curr, tokens[len(tokens)-1], nil
}

func parseArrayIndex(tok string, length int, allowAppend bool) (int, error) {
	if tok == "-" {
		if allowAppend {
			return length, nil
		}
		return 0, errors.New("array index '-' is only valid for add")
	}
	if len(tok) > 1 && tok[0] == '0' {
		return 0, fmt.Errorf("leading zeros in array index %q", tok)
	}
	idx, err := strconv.Atoi(tok)
	if err != nil || idx < 0 {
		return 0, fmt.Errorf("invalid array index %q", tok)
	}
	if allowAppend {
		if idx > length {
			return 0, fmt.Errorf("array index %d out of bounds (len %d)", idx, length)
		}
		return idx, nil
	}
	if idx >= length {
		return 0, fmt.Errorf("array index %d out of bounds (len %d)", idx, length)
	}
	return idx, nil
}

func setParentArray(doc any, tokens []string, newArr []any) (any, error) {
	if len(tokens) == 1 {
		return newArr, nil
	}
	grand, key, err := resolveParent(doc, tokens[:len(tokens)-1])
	if err != nil {
		return nil, err
	}
	switch node := grand.(type) {
	case map[string]any:
		node[key] = newArr
		return doc, nil
	case []any:
		idx, err := parseArrayIndex(key, len(node), false)
		if err != nil {
			return nil, err
		}
		node[idx] = newArr
		return doc, nil
	default:
		return nil, fmt.Errorf("unexpected parent type %T", grand)
	}
}

func normalizePatchValue(v any) (any, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return decodeJSONPreserveNumbers(buf.Bytes())
}

func jsonPatchAdd(doc any, tokens []string, value any) (any, error) {
	normVal, err := normalizePatchValue(value)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return normVal, nil
	}
	parent, key, err := resolveParent(doc, tokens)
	if err != nil {
		return nil, err
	}
	switch node := parent.(type) {
	case map[string]any:
		node[key] = normVal
		return doc, nil
	case []any:
		idx, err := parseArrayIndex(key, len(node), true)
		if err != nil {
			return nil, err
		}
		next := make([]any, len(node)+1)
		copy(next, node[:idx])
		next[idx] = normVal
		copy(next[idx+1:], node[idx:])
		return setParentArray(doc, tokens, next)
	default:
		return nil, fmt.Errorf("cannot add property to %T", parent)
	}
}

func jsonPatchReplace(doc any, tokens []string, value any) (any, error) {
	normVal, err := normalizePatchValue(value)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return normVal, nil
	}
	parent, key, err := resolveParent(doc, tokens)
	if err != nil {
		return nil, err
	}
	switch node := parent.(type) {
	case map[string]any:
		if _, ok := node[key]; !ok {
			return nil, fmt.Errorf("object key %q does not exist", key)
		}
		node[key] = normVal
		return doc, nil
	case []any:
		idx, err := parseArrayIndex(key, len(node), false)
		if err != nil {
			return nil, err
		}
		node[idx] = normVal
		return doc, nil
	default:
		return nil, fmt.Errorf("cannot replace property on %T", parent)
	}
}

func jsonPatchRemove(doc any, tokens []string) (any, error) {
	if len(tokens) == 0 {
		return nil, errors.New("cannot remove root document")
	}
	parent, key, err := resolveParent(doc, tokens)
	if err != nil {
		return nil, err
	}
	switch node := parent.(type) {
	case map[string]any:
		if _, ok := node[key]; !ok {
			return nil, fmt.Errorf("object key %q does not exist", key)
		}
		delete(node, key)
		return doc, nil
	case []any:
		idx, err := parseArrayIndex(key, len(node), false)
		if err != nil {
			return nil, err
		}
		next := make([]any, len(node)-1)
		copy(next, node[:idx])
		copy(next[idx:], node[idx+1:])
		return setParentArray(doc, tokens, next)
	default:
		return nil, fmt.Errorf("cannot remove property from %T", parent)
	}
}

func jsonPatchTest(doc any, tokens []string, expected any) error {
	normExpected, err := normalizePatchValue(expected)
	if err != nil {
		return err
	}
	actual := doc
	if len(tokens) > 0 {
		parent, key, err := resolveParent(doc, tokens)
		if err != nil {
			return err
		}
		switch node := parent.(type) {
		case map[string]any:
			var ok bool
			actual, ok = node[key]
			if !ok {
				return fmt.Errorf("object key %q does not exist", key)
			}
		case []any:
			idx, err := parseArrayIndex(key, len(node), false)
			if err != nil {
				return err
			}
			actual = node[idx]
		default:
			return fmt.Errorf("cannot inspect %T", parent)
		}
	}
	if !jsonValuesEqual(actual, normExpected) {
		return errors.New("test value mismatch")
	}
	return nil
}

func jsonValuesEqual(a, b any) bool {
	if na, okA := a.(json.Number); okA {
		if nb, okB := b.(json.Number); okB {
			if na == nb {
				return true
			}
			fa, errA := na.Float64()
			fb, errB := nb.Float64()
			return errA == nil && errB == nil && fa == fb
		}
		return false
	}
	return reflect.DeepEqual(a, b)
}

// IsHeaderBlocked 检查请求头是否属于禁止插件读取或修改的敏感/传输控制头。
func IsHeaderBlocked(name string) bool {
	_, ok := blockedMutableHeaders[strings.ToLower(strings.TrimSpace(name))]
	return ok
}

// ApplyHeaderPatch 应用受控的 HTTP 头修改，硬拒绝敏感头与传输控制头。
func ApplyHeaderPatch(headers http.Header, ops []HeaderPatchOp) ([]string, error) {
	if len(ops) == 0 {
		return nil, nil
	}
	if len(ops) > MaxHeaderOps {
		return nil, fmt.Errorf("header patch op count %d exceeds limit %d", len(ops), MaxHeaderOps)
	}
	mutated := make([]string, 0, len(ops))
	for i, op := range ops {
		name := strings.TrimSpace(op.Name)
		if name == "" || strings.ContainsAny(name, "\r\n:") {
			return nil, fmt.Errorf("headerPatch[%d]: invalid header name %q", i, op.Name)
		}
		if IsHeaderBlocked(name) {
			return nil, fmt.Errorf("headerPatch[%d]: header %q is protected", i, name)
		}
		kind := strings.ToLower(strings.TrimSpace(op.Op))
		switch kind {
		case "set":
			if len(op.Value) > MaxHeaderValue || strings.ContainsAny(op.Value, "\r\n") {
				return nil, fmt.Errorf("headerPatch[%d]: invalid value for %q", i, name)
			}
			headers.Set(name, op.Value)
		case "remove":
			headers.Del(name)
		default:
			return nil, fmt.Errorf("headerPatch[%d]: unsupported op %q", i, op.Op)
		}
		mutated = append(mutated, http.CanonicalHeaderKey(name))
	}
	return mutated, nil
}
