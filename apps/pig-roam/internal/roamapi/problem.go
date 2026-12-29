package roamapi

import (
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Problem represents what went wrong in plain words with details for expansion/copy
// (apps/p4/src/api/v1/shared/problem.ts).
type Problem struct {
	Message contracts.MessageData `json:"message"`
	Details string                `json:"details"`
}

// ProblemSchema is the Chord schema for Problem.
var ProblemSchema = contracts.Obj(
	contracts.Prop("message", contracts.MessageSchema),
	contracts.Prop("details", contracts.Str()),
)
