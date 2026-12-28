package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/dop251/goja"
)

const maxCallStackSize = 128

var (
	errExecTimeout = errors.New("extension execution timeout")
	errOutputLimit = errors.New("extension decision exceeds output size limit")
)

// CompiledExtension 持有已编译字节码和校验后的清单摘要，供多次隔离执行复用。
type CompiledExtension struct {
	Manifest          *Manifest
	ContentDigest     string
	Program           *goja.Program
	Timeout           time.Duration
	DeclaredHooks     map[Hook]bool
	DeclaredProviders map[string]string
	DeclaredActions   map[string]string
	DeclaredEvents    map[string]string
}

// HostCallbacks 提供受权限和截止时间约束的宿主辅助回调。
type HostCallbacks struct {
	GetSafeHeader func(name string) (string, bool)
	KVGet         func(ctx context.Context, scope, key string) (any, int64, bool, error)
	KVPut         func(ctx context.Context, scope, key string, value any, ttlSeconds int64) (int64, error)
	KVDelete      func(ctx context.Context, scope, key string) error
	KVCAS         func(ctx context.Context, scope, key string, expectedVersion int64, value any, ttlSeconds int64) (bool, int64, error)
}

func runWithInterrupt(ctx context.Context, vm *goja.Runtime, timeout time.Duration, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if timeout <= 0 {
		timeout = time.Duration(DefaultTimeoutMS) * time.Millisecond
	}
	if timeout > time.Duration(MaxTimeoutMS)*time.Millisecond {
		timeout = time.Duration(MaxTimeoutMS) * time.Millisecond
	}
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem <= 0 {
			return context.DeadlineExceeded
		} else if rem < timeout {
			timeout = rem
		}
	}

	done := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		vm.Interrupt(errExecTimeout)
	})
	defer func() {
		timer.Stop()
		close(done)
	}()

	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()

	var execErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				execErr = fmt.Errorf("extension panic: %v", r)
			}
		}()
		execErr = fn()
	}()
	if execErr != nil {
		var intr *goja.InterruptedError
		if errors.As(execErr, &intr) {
			if v, ok := intr.Value().(error); ok {
				return v
			}
			return fmt.Errorf("extension interrupted: %v", intr.Value())
		}
		return execErr
	}
	return nil
}

type compiledJSDefinition struct {
	hooks     map[Hook]goja.Callable
	providers map[string]goja.Callable
	actions   map[string]goja.Callable
	events    map[string]goja.Callable
}

func extractCallablesMap(vm *goja.Runtime, obj *goja.Object, field string) map[string]goja.Callable {
	out := make(map[string]goja.Callable)
	val := obj.Get(field)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return out
	}
	sub := val.ToObject(vm)
	for _, key := range sub.Keys() {
		fn, ok := goja.AssertFunction(sub.Get(key))
		if !ok {
			panic(vm.NewTypeError(field + "." + key + " must be a function"))
		}
		out[key] = fn
	}
	return out
}

func extractDefinitionFromVM(vm *goja.Runtime, program *goja.Program, ctx context.Context, timeout time.Duration) (*compiledJSDefinition, error) {
	vm.SetMaxCallStackSize(maxCallStackSize)
	defined := false
	def := &compiledJSDefinition{
		hooks:     make(map[Hook]goja.Callable),
		providers: make(map[string]goja.Callable),
		actions:   make(map[string]goja.Callable),
		events:    make(map[string]goja.Callable),
	}

	if err := vm.Set("defineExtension", func(call goja.FunctionCall) goja.Value {
		if defined {
			panic(vm.NewTypeError("defineExtension must only be called once"))
		}
		if len(call.Arguments) != 1 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			panic(vm.NewTypeError("defineExtension expects an object argument"))
		}
		defObj := call.Arguments[0].ToObject(vm)
		for k, fn := range extractCallablesMap(vm, defObj, "hooks") {
			def.hooks[Hook(k)] = fn
		}
		def.providers = extractCallablesMap(vm, defObj, "providers")
		def.actions = extractCallablesMap(vm, defObj, "actions")
		def.events = extractCallablesMap(vm, defObj, "events")
		defined = true
		return goja.Undefined()
	}); err != nil {
		return nil, err
	}

	err := runWithInterrupt(ctx, vm, timeout, func() error {
		_, err := vm.RunProgram(program)
		return err
	})
	if err != nil {
		return nil, err
	}
	if !defined {
		return nil, errors.New("entrypoint did not call defineExtension")
	}
	return def, nil
}

// CompileJavaScript 编译并静态校验扩展脚本（仅暴露 defineExtension，不执行任何 Hook/provider/action）。
func CompileJavaScript(manifest *Manifest, source string, digest string) (*CompiledExtension, error) {
	if manifest == nil {
		return nil, errors.New("nil manifest")
	}
	name := manifest.Metadata.ID + "/" + manifest.Runtime.Entrypoint
	program, err := goja.Compile(name, source, true)
	if err != nil {
		return nil, fmt.Errorf("compile javascript: %w", err)
	}

	vm := goja.New()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	def, err := extractDefinitionFromVM(vm, program, ctx, 100*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("validate entrypoint: %w", err)
	}

	declared := make(map[Hook]bool, len(manifest.Hooks))
	for _, h := range manifest.Hooks {
		if _, ok := def.hooks[h]; !ok {
			return nil, fmt.Errorf("manifest declares hook %q but script does not export it", h)
		}
		declared[h] = true
	}

	declaredProviders := make(map[string]string, len(manifest.Providers))
	for _, p := range manifest.Providers {
		if p.Operation == "disable" {
			continue
		}
		if _, ok := def.providers[p.Function]; !ok {
			return nil, fmt.Errorf("manifest declares provider %q -> %q but script does not export it", p.Point, p.Function)
		}
		declaredProviders[p.Point] = p.Function
	}

	declaredActions := make(map[string]string, len(manifest.Actions))
	for _, a := range manifest.Actions {
		if _, ok := def.actions[a.Function]; !ok {
			return nil, fmt.Errorf("manifest declares action %q -> %q but script does not export it", a.Name, a.Function)
		}
		declaredActions[a.Name] = a.Function
	}

	declaredEvents := make(map[string]string, len(manifest.Subscriptions))
	for _, sub := range manifest.Subscriptions {
		if _, ok := def.events[sub.Function]; !ok {
			return nil, fmt.Errorf("manifest declares event subscription %q -> %q but script does not export it", sub.Event, sub.Function)
		}
		declaredEvents[sub.Event] = sub.Function
	}

	return &CompiledExtension{
		Manifest:          manifest,
		ContentDigest:     digest,
		Program:           program,
		Timeout:           time.Duration(manifest.EffectiveTimeoutMS()) * time.Millisecond,
		DeclaredHooks:     declared,
		DeclaredProviders: declaredProviders,
		DeclaredActions:   declaredActions,
		DeclaredEvents:    declaredEvents,
	}, nil
}

// ExecuteHook 在全新隔离的 goja.Runtime 中执行单次 Hook 调用并校验返回决策。
func ExecuteHook(
	ctx context.Context,
	compiled *CompiledExtension,
	hook Hook,
	projectedCtx map[string]any,
	granted PermissionSet,
	callbacks HostCallbacks,
) (*Decision, time.Duration, error) {
	start := time.Now()
	if compiled == nil || compiled.Program == nil {
		return nil, 0, errors.New("extension is not compiled")
	}
	if !compiled.DeclaredHooks[hook] {
		return &Decision{Action: ActionPass}, 0, nil
	}
	// 初始化、Hook 与宿主回调共享同一截止时间，不能各自重新获得完整预算。
	timeout := compiled.Timeout
	if timeout <= 0 || timeout > time.Duration(MaxTimeoutMS)*time.Millisecond {
		timeout = time.Duration(DefaultTimeoutMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStackSize)

	def, err := extractDefinitionFromVM(vm, compiled.Program, ctx, timeout)
	if err != nil {
		return nil, time.Since(start), err
	}
	fn, ok := def.hooks[hook]
	if !ok {
		return nil, time.Since(start), fmt.Errorf("hook %q not found", hook)
	}

	jsCtxObj := vm.NewObject()
	for k, v := range projectedCtx {
		_ = jsCtxObj.Set(k, v)
	}
	injectDecisionHelpers(vm, jsCtxObj)
	injectHostCallbacks(ctx, vm, jsCtxObj, granted, callbacks)

	var result goja.Value
	var exported any
	err = runWithInterrupt(ctx, vm, timeout, func() error {
		var callErr error
		result, callErr = fn(goja.Undefined(), jsCtxObj)
		if callErr == nil && result != nil && !goja.IsUndefined(result) && !goja.IsNull(result) {
			exported = result.Export()
		}
		return callErr
	})
	elapsed := time.Since(start)
	if err != nil {
		return nil, elapsed, err
	}
	if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
		return &Decision{Action: ActionPass}, elapsed, nil
	}

	raw, err := json.Marshal(exported)
	if err != nil {
		return nil, elapsed, fmt.Errorf("marshal decision: %w", err)
	}
	if len(raw) > MaxJSONBytes {
		return nil, elapsed, errOutputLimit
	}

	var decision Decision
	dec := json.NewDecoder(bytesReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&decision); err != nil {
		return nil, elapsed, fmt.Errorf("decode decision: %w", err)
	}
	if err := ValidateDecision(hook, &decision, granted); err != nil {
		return nil, elapsed, err
	}
	return &decision, elapsed, nil
}

func injectDecisionHelpers(vm *goja.Runtime, ctxObj *goja.Object) {
	_ = ctxObj.Set("pass", func(call goja.FunctionCall) goja.Value {
		out := map[string]any{"action": string(ActionPass)}
		if len(call.Arguments) == 1 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			if exported := call.Arguments[0].Export(); exported != nil {
				if obj, ok := exported.(map[string]any); ok {
					out["audit"] = obj
				} else {
					out["reason"] = call.Arguments[0].String()
				}
			}
		} else if len(call.Arguments) >= 2 {
			if !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
				out["reason"] = call.Arguments[0].String()
			}
			if !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
				out["audit"] = call.Arguments[1].Export()
			}
		}
		return vm.ToValue(out)
	})
	_ = ctxObj.Set("skip", func(call goja.FunctionCall) goja.Value {
		reason := "skipped"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			reason = call.Arguments[0].String()
		}
		out := map[string]any{"action": string(ActionSkipCandidate), "reason": reason}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			out["audit"] = call.Arguments[1].Export()
		}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			if opts, ok := call.Arguments[2].Export().(map[string]any); ok {
				if scope, ok := opts["scope"].(string); ok && scope != "" {
					out["scope"] = scope
				}
			}
		}
		return vm.ToValue(out)
	})
	_ = ctxObj.Set("skipKey", func(call goja.FunctionCall) goja.Value {
		reason := "skipped"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			reason = call.Arguments[0].String()
		}
		out := map[string]any{"action": string(ActionSkipCandidate), "scope": "key", "reason": reason}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			out["audit"] = call.Arguments[1].Export()
		}
		return vm.ToValue(out)
	})
	_ = ctxObj.Set("defer", func(call goja.FunctionCall) goja.Value {
		reason := "deferred"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			reason = call.Arguments[0].String()
		}
		return vm.ToValue(map[string]any{"action": string(ActionDeferCandidate), "reason": reason})
	})
	_ = ctxObj.Set("reject", func(call goja.FunctionCall) goja.Value {
		reason := "rejected"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			reason = call.Arguments[0].String()
		}
		out := map[string]any{"action": string(ActionRejectRequest), "reason": reason}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			out["message"] = call.Arguments[1].String()
		}
		if len(call.Arguments) > 2 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
			out["statusCode"] = call.Arguments[2].ToInteger()
		}
		return vm.ToValue(out)
	})
	_ = ctxObj.Set("rewriteRequest", func(call goja.FunctionCall) goja.Value {
		reason := "rewrite"
		var patch any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			patch = call.Arguments[0].Export()
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			reason = call.Arguments[1].String()
		}
		return vm.ToValue(map[string]any{
			"action": string(ActionRewriteRequest),
			"reason": reason,
			"patch":  patch,
		})
	})
	_ = ctxObj.Set("rewriteHeaders", func(call goja.FunctionCall) goja.Value {
		reason := "rewrite_headers"
		var ops any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			ops = call.Arguments[0].Export()
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			reason = call.Arguments[1].String()
		}
		return vm.ToValue(map[string]any{
			"action":       string(ActionRewriteHeaders),
			"reason":       reason,
			"headersPatch": ops,
		})
	})
	_ = ctxObj.Set("rankCandidates", func(call goja.FunctionCall) goja.Value {
		reason := "ranked"
		var order any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			order = call.Arguments[0].Export()
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			reason = call.Arguments[1].String()
		}
		return vm.ToValue(map[string]any{
			"action":         string(ActionRankCandidates),
			"reason":         reason,
			"candidateOrder": order,
		})
	})
	_ = ctxObj.Set("rewriteResponse", func(call goja.FunctionCall) goja.Value {
		reason := "rewrite_response"
		var patch any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			patch = call.Arguments[0].Export()
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			reason = call.Arguments[1].String()
		}
		return vm.ToValue(map[string]any{
			"action": string(ActionRewriteResp),
			"reason": reason,
			"patch":  patch,
		})
	})
	_ = ctxObj.Set("rewriteEvent", func(call goja.FunctionCall) goja.Value {
		reason := "rewrite_event"
		var patch any
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			patch = call.Arguments[0].Export()
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			reason = call.Arguments[1].String()
		}
		return vm.ToValue(map[string]any{
			"action": string(ActionRewriteEvent),
			"reason": reason,
			"patch":  patch,
		})
	})
	_ = ctxObj.Set("retry", func(call goja.FunctionCall) goja.Value {
		reason := "retry_suggested"
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			reason = call.Arguments[0].String()
		}
		out := map[string]any{"action": string(ActionRetry), "reason": reason}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			out["audit"] = call.Arguments[1].Export()
		}
		return vm.ToValue(out)
	})
}

// ExecuteNamedFunction 在全新隔离的 goja.Runtime 中执行扩展导出的 provider、action 或 event 函数。
func ExecuteNamedFunction(
	ctx context.Context,
	compiled *CompiledExtension,
	section string,
	fnName string,
	input map[string]any,
	granted PermissionSet,
	callbacks HostCallbacks,
) (any, time.Duration, error) {
	start := time.Now()
	if compiled == nil || compiled.Program == nil {
		return nil, 0, errors.New("extension is not compiled")
	}

	timeout := compiled.Timeout
	if timeout <= 0 || timeout > time.Duration(MaxTimeoutMS)*time.Millisecond {
		timeout = time.Duration(DefaultTimeoutMS) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStackSize)

	def, err := extractDefinitionFromVM(vm, compiled.Program, ctx, timeout)
	if err != nil {
		return nil, time.Since(start), err
	}

	var fn goja.Callable
	var ok bool
	switch section {
	case "providers":
		fn, ok = def.providers[fnName]
	case "actions":
		fn, ok = def.actions[fnName]
	case "events":
		fn, ok = def.events[fnName]
	default:
		return nil, time.Since(start), fmt.Errorf("unknown function section %q", section)
	}
	if !ok {
		return nil, time.Since(start), fmt.Errorf("%s.%s not found", section, fnName)
	}

	jsCtxObj := vm.NewObject()
	for k, v := range input {
		_ = jsCtxObj.Set(k, v)
	}
	injectHostCallbacks(ctx, vm, jsCtxObj, granted, callbacks)

	var result goja.Value
	var exported any
	err = runWithInterrupt(ctx, vm, timeout, func() error {
		var callErr error
		result, callErr = fn(goja.Undefined(), jsCtxObj)
		if callErr == nil && result != nil && !goja.IsUndefined(result) && !goja.IsNull(result) {
			exported = result.Export()
		}
		return callErr
	})
	elapsed := time.Since(start)
	if err != nil {
		return nil, elapsed, err
	}
	if result == nil || goja.IsUndefined(result) || goja.IsNull(result) {
		return nil, elapsed, nil
	}
	raw, err := json.Marshal(exported)
	if err != nil {
		return nil, elapsed, fmt.Errorf("marshal function result: %w", err)
	}
	if len(raw) > MaxJSONBytes {
		return nil, elapsed, errOutputLimit
	}
	var decoded any
	dec := json.NewDecoder(bytesReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil {
		return nil, elapsed, fmt.Errorf("decode function result: %w", err)
	}
	return decoded, elapsed, nil
}

func injectHostCallbacks(ctx context.Context, vm *goja.Runtime, ctxObj *goja.Object, granted PermissionSet, callbacks HostCallbacks) {
	if granted.Has(PermRequestReadHeaders) && callbacks.GetSafeHeader != nil {
		_ = ctxObj.Set("getSafeHeader", func(call goja.FunctionCall) goja.Value {
			if ctx.Err() != nil {
				panic(vm.NewGoError(ctx.Err()))
			}
			if len(call.Arguments) < 1 {
				return goja.Null()
			}
			val, ok := callbacks.GetSafeHeader(call.Arguments[0].String())
			if !ok {
				return goja.Null()
			}
			return vm.ToValue(val)
		})
	}

	canReadKV := granted.Has(PermStateKVRead) && callbacks.KVGet != nil
	canWriteKV := granted.Has(PermStateKVWrite) && callbacks.KVPut != nil && callbacks.KVDelete != nil && callbacks.KVCAS != nil
	if !canReadKV && !canWriteKV {
		return
	}
	stateObj := vm.NewObject()
	if canReadKV {
		_ = stateObj.Set("get", func(call goja.FunctionCall) goja.Value {
			if ctx.Err() != nil {
				panic(vm.NewGoError(ctx.Err()))
			}
			scope, key := parseKVScopeKey(vm, call)
			val, ver, ok, err := callbacks.KVGet(ctx, scope, key)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			if !ok {
				return goja.Null()
			}
			return vm.ToValue(map[string]any{"value": val, "version": ver})
		})
	}
	if canWriteKV {
		_ = stateObj.Set("put", func(call goja.FunctionCall) goja.Value {
			if ctx.Err() != nil {
				panic(vm.NewGoError(ctx.Err()))
			}
			if len(call.Arguments) < 2 {
				panic(vm.NewTypeError("state.put(key, value, opts?) requires key and value"))
			}
			scope := "default"
			var ttl int64
			key := call.Arguments[0].String()
			val := call.Arguments[1].Export()
			if len(call.Arguments) >= 3 && !goja.IsUndefined(call.Arguments[2]) && !goja.IsNull(call.Arguments[2]) {
				opts := call.Arguments[2].ToObject(vm)
				if s := opts.Get("scope"); s != nil && !goja.IsUndefined(s) && !goja.IsNull(s) {
					scope = s.String()
				}
				if t := opts.Get("ttlSeconds"); t != nil && !goja.IsUndefined(t) && !goja.IsNull(t) {
					ttl = t.ToInteger()
				}
			}
			ver, err := callbacks.KVPut(ctx, scope, key, val, ttl)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return vm.ToValue(map[string]any{"version": ver})
		})
		_ = stateObj.Set("delete", func(call goja.FunctionCall) goja.Value {
			if ctx.Err() != nil {
				panic(vm.NewGoError(ctx.Err()))
			}
			scope, key := parseKVScopeKey(vm, call)
			if err := callbacks.KVDelete(ctx, scope, key); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = stateObj.Set("compareAndSwap", func(call goja.FunctionCall) goja.Value {
			if ctx.Err() != nil {
				panic(vm.NewGoError(ctx.Err()))
			}
			if len(call.Arguments) < 3 {
				panic(vm.NewTypeError("state.compareAndSwap(key, expectedVersion, value, opts?) requires 3 arguments"))
			}
			key := call.Arguments[0].String()
			expectedVer := call.Arguments[1].ToInteger()
			val := call.Arguments[2].Export()
			scope := "default"
			var ttl int64
			if len(call.Arguments) >= 4 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
				opts := call.Arguments[3].ToObject(vm)
				if s := opts.Get("scope"); s != nil && !goja.IsUndefined(s) && !goja.IsNull(s) {
					scope = s.String()
				}
				if t := opts.Get("ttlSeconds"); t != nil && !goja.IsUndefined(t) && !goja.IsNull(t) {
					ttl = t.ToInteger()
				}
			}
			swapped, ver, err := callbacks.KVCAS(ctx, scope, key, expectedVer, val, ttl)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			return vm.ToValue(map[string]any{"swapped": swapped, "version": ver})
		})
	}
	_ = ctxObj.Set("state", stateObj)
}

func parseKVScopeKey(vm *goja.Runtime, call goja.FunctionCall) (string, string) {
	if len(call.Arguments) < 1 {
		panic(vm.NewTypeError("key is required"))
	}
	key := call.Arguments[0].String()
	scope := "default"
	if len(call.Arguments) >= 2 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
		opts := call.Arguments[1].ToObject(vm)
		if s := opts.Get("scope"); s != nil && !goja.IsUndefined(s) && !goja.IsNull(s) {
			scope = s.String()
		}
	}
	return scope, key
}

type byteSliceReader struct {
	data []byte
	pos  int
}

func bytesReader(b []byte) *byteSliceReader {
	return &byteSliceReader{data: b}
}

func (r *byteSliceReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
