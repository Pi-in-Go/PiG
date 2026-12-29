package roamapi

import (
	"sync"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/schema"
)

var compiledValidators sync.Map // map[any]*schema.Validator

// CheckValue checks value against s at a plugin's trust boundary
// (apps/p4/src/api/v1/shared/check-value.ts).
// Returns ("", true) when value satisfies s, or ("<pointer>: <message>", false)
// describing the first validation error.
func CheckValue(s contracts.Schema, value any) (string, bool) {
	if s.Node == nil {
		return "/: invalid schema", false
	}
	return CheckJSONSchema(s.Node, value)
}

// CheckJSONSchema checks value against a raw JSON schema node (e.g. schema.Schema or bool).
func CheckJSONSchema(s schema.JsonSchema, value any) (string, bool) {
	if s == nil {
		return "/: invalid schema", false
	}
	var validator *schema.Validator
	if cached, ok := compiledValidators.Load(s); ok {
		validator = cached.(*schema.Validator)
	} else {
		compiled, err := schema.Compile(s, schema.CompileOptions{})
		if err != nil {
			return "/: " + err.Error(), false
		}
		actual, _ := compiledValidators.LoadOrStore(s, compiled)
		validator = actual.(*schema.Validator)
	}
	ok, err := validator.Check(value)
	if err != nil {
		return "/: " + err.Error(), false
	}
	if ok {
		return "", true
	}
	errs, err := validator.Errors(value)
	if err != nil {
		return "/: " + err.Error(), false
	}
	if len(errs) == 0 {
		return "/: validation failed", false
	}
	first := errs[0]
	path := first.Path
	if path == "" {
		path = "/"
	}
	return path + ": " + first.Message, false
}
