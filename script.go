package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// applyProfileScript runs a Clash Verge style JS override:
//
//	function main(config) { ...; return config; }
//
// config has the same shape as Profile JSON (nodes, groups, rules, providers,
// provider_nodes, ...). The returned object replaces a deep copy of the
// profile for core config generation; the stored profile is not modified.
func applyProfileScript(p *Profile, script string) (*Profile, error) {
	if strings.TrimSpace(script) == "" || p == nil {
		return p, nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	timer := time.AfterFunc(3*time.Second, func() { vm.Interrupt("script timed out") })
	defer timer.Stop()

	if _, err := vm.RunString(script); err != nil {
		return nil, fmt.Errorf("script: %w", err)
	}
	mainVal := vm.Get("main")
	if mainVal == nil || goja.IsUndefined(mainVal) || goja.IsNull(mainVal) {
		return nil, errors.New("script must define function main(config)")
	}
	mainFn, ok := goja.AssertFunction(mainVal)
	if !ok {
		return nil, errors.New("main is not a function")
	}
	jsonObj := vm.Get("JSON").ToObject(vm)
	parseFn, _ := goja.AssertFunction(jsonObj.Get("parse"))
	stringifyFn, _ := goja.AssertFunction(jsonObj.Get("stringify"))
	profileObj, err := parseFn(goja.Undefined(), vm.ToValue(string(raw)))
	if err != nil {
		return nil, err
	}
	result, err := mainFn(goja.Undefined(), profileObj)
	if err != nil {
		return nil, fmt.Errorf("main(config): %w", err)
	}
	if goja.IsUndefined(result) || goja.IsNull(result) {
		return nil, errors.New("main(config) must return the config object")
	}
	strVal, err := stringifyFn(goja.Undefined(), result)
	if err != nil {
		return nil, err
	}
	outRaw := []byte(strVal.String())
	var out Profile
	if err := json.Unmarshal(outRaw, &out); err != nil {
		return nil, fmt.Errorf("script result is not a valid profile: %w", err)
	}
	if len(out.Nodes) == 0 {
		return nil, errors.New("script result has no nodes")
	}
	out.UpdatedAt = p.UpdatedAt
	out.LastRuleSkipped = ""
	return &out, nil
}

// validateScript checks a script against the supplied profile without
// changing stored state.
func validateScript(p *Profile, script string) error {
	_, err := applyProfileScript(p, script)
	return err
}
