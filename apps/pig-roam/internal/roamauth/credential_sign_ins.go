package roamauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord"
	chordctx "github.com/Pi-in-Go/PiG/chord/context"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

const (
	// SignInDeadline is how long a sign-in may take before it ends.
	// Upstream: apps/p4/plugins/auth/credential-sign-ins.ts (`DEADLINE_MS`).
	SignInDeadline = 10 * time.Minute

	// SignInKeptDuration is how long a finished sign-in's credential waits for its make
	// and how long CredentialSignIns outlives a person's last page.
	// Upstream: apps/p4/plugins/auth/credential-sign-ins.ts (`KEPT_MS`).
	SignInKeptDuration = 15 * time.Minute

	// SignInReplaceTimeout is how long a new start waits for the flow it replaces to end.
	// Upstream: apps/p4/plugins/auth/credential-sign-ins.ts (`REPLACE_MS`).
	SignInReplaceTimeout = 5 * time.Second
)

// SignInOptions configures CredentialSignIns timers and error reporting (chiefly for tests).
type SignInOptions struct {
	Deadline       time.Duration
	KeptDuration   time.Duration
	ReplaceTimeout time.Duration
	OnError        func(label, detail string)
}

// moveQueue serializes start, cancel, and adopt in strict FIFO order without retaining results.
type moveQueue struct {
	mu   sync.Mutex
	tail chan struct{}
}

func runMove[T any](q *moveQueue, fn func() (T, error)) (T, error) {
	q.mu.Lock()
	prev := q.tail
	done := make(chan struct{})
	q.tail = done
	q.mu.Unlock()

	if prev != nil {
		<-prev
	}
	defer func() {
		close(done)
		q.mu.Lock()
		if q.tail == done {
			q.tail = nil
		}
		q.mu.Unlock()
	}()
	return fn()
}

type heldCredential struct {
	flow           FlowName
	thing          *ThingID
	credential     delta.JsonValue
	source         *LoginSource
	implementation *CredentialFlow
	timer          *time.Timer
}

type openQuestion struct {
	prompt  Prompt
	answerC chan string
}

type runningSignIn struct {
	attempt AttemptID
	flow    *CredentialFlow
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}

	mu          sync.Mutex
	lifetime    context.Context
	deadline    *time.Timer
	expired     bool
	ended       bool
	interrupted bool
	question    *openQuestion
}

func newRunningSignIn(attempt AttemptID, flow *CredentialFlow, lifetime context.Context, deadline time.Duration) *runningSignIn {
	ctx, cancel := context.WithCancel(lifetime)
	r := &runningSignIn{
		attempt:  attempt,
		flow:     flow,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		lifetime: lifetime,
	}
	r.deadline = time.AfterFunc(deadline, func() {
		r.mu.Lock()
		r.expired = true
		r.mu.Unlock()
		cancel()
	})
	return r
}

func (r *runningSignIn) end() {
	r.mu.Lock()
	r.ended = true
	r.mu.Unlock()
	r.deadline.Stop()
	r.cancel()
}

func (r *runningSignIn) interrupt() {
	r.mu.Lock()
	r.interrupted = true
	r.mu.Unlock()
	r.deadline.Stop()
	r.cancel()
}

func (r *runningSignIn) close() {
	r.deadline.Stop()
	r.cancel()
}

func (r *runningSignIn) why() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended {
		return "ended"
	}
	if r.expired {
		return "expired"
	}
	if r.interrupted || r.lifetime.Err() != nil {
		return "stopped"
	}
	return "failed"
}

func (r *runningSignIn) ask(promptCtx context.Context, input ai.AuthPrompt, onPrompt func(*Prompt)) (string, error) {
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	if promptCtx != nil && promptCtx != r.ctx {
		stop := context.AfterFunc(promptCtx, cancel)
		defer stop()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	p := promptOf(input)
	q := &openQuestion{prompt: p, answerC: make(chan string, 1)}
	r.mu.Lock()
	r.question = q
	r.mu.Unlock()
	onPrompt(&p)

	select {
	case val := <-q.answerC:
		r.mu.Lock()
		if r.question == q {
			r.question = nil
		}
		r.mu.Unlock()
		onPrompt(nil)
		return val, nil
	case <-ctx.Done():
		r.mu.Lock()
		cleared := false
		if r.question == q {
			r.question = nil
			cleared = true
		}
		r.mu.Unlock()
		if cleared {
			onPrompt(nil)
		}
		return "", ctx.Err()
	}
}

func (r *runningSignIn) answer(prompt PromptID, value string) error {
	r.mu.Lock()
	q := r.question
	if q == nil || q.prompt.Prompt != prompt {
		r.mu.Unlock()
		return invalidArgsError("auth: that question is no longer asked")
	}
	if q.prompt.Type == "select" {
		valid := false
		for _, opt := range q.prompt.Options {
			if opt.Option == value {
				valid = true
				break
			}
		}
		if !valid {
			r.mu.Unlock()
			return invalidArgsError("auth: pick one of the options")
		}
	}
	r.question = nil
	r.mu.Unlock()
	q.answerC <- value
	return nil
}

// ServeCredentialSignIns serves CredentialSignIns (local, per-person, untraced, 15m linger)
// and CredentialSignIn (remote, person-admitted) on h.
// Upstream: apps/p4/plugins/auth/credential-sign-ins.ts (`serveCredentialSignIns`).
func ServeCredentialSignIns(h host.FacetHost, opts ...SignInOptions) error {
	var opt SignInOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	deadline := opt.Deadline
	if deadline <= 0 {
		deadline = SignInDeadline
	}
	keptDuration := opt.KeptDuration
	if keptDuration <= 0 {
		keptDuration = SignInKeptDuration
	}
	replaceTimeout := opt.ReplaceTimeout
	if replaceTimeout <= 0 {
		replaceTimeout = SignInReplaceTimeout
	}
	reportErr := opt.OnError
	if reportErr == nil {
		reportErr = func(string, string) {}
	}

	linger := keptDuration
	if err := h.Serve(
		CredentialSignIns,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			flowsReg := self.Registry(base.EraseRegistry(CredentialFlows))
			attemptW := self.Writable(nil)

			var (
				mu        sync.Mutex
				held      = make(map[AttemptID]*heldCredential)
				current   *runningSignIn
				closed    bool
				lifeCtx   context.Context
				lifeStop  context.CancelFunc
				liveReady = make(chan struct{})
			)
			lifeCtx, lifeStop = context.WithCancel(context.Background())
			moves := &moveQueue{}

			self.Open(
				func(_ context.Context) (any, error) {
					close(liveReady)
					return struct{}{}, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					mu.Lock()
					closed = true
					lifeStop()
					for _, hc := range held {
						hc.timer.Stop()
					}
					clear(held)
					mu.Unlock()
					return nil
				},
			)

			var publishMu sync.Mutex
			publishForAttempt := func(running *runningSignIn, next delta.JsonValue) {
				publishMu.Lock()
				defer publishMu.Unlock()
				mu.Lock()
				ok := current == running && !closed
				mu.Unlock()
				if ok {
					_ = attemptW.Set(next)
				}
			}

			drop := func(id AttemptID, replacement delta.JsonValue) {
				publishMu.Lock()
				defer publishMu.Unlock()
				mu.Lock()
				if hc, ok := held[id]; ok {
					hc.timer.Stop()
					delete(held, id)
				}
				isClosed := closed
				mu.Unlock()
				if !isClosed {
					if curVal, _ := attemptW.Value().(*delta.JsonObject); curVal != nil && AttemptID(jsonStr(curVal, "attempt")) == id {
						_ = attemptW.Set(replacement)
					}
				}
			}

			withdraw := func(id AttemptID) {
				publishMu.Lock()
				defer publishMu.Unlock()
				mu.Lock()
				if hc, ok := held[id]; ok {
					hc.timer.Stop()
					delete(held, id)
				}
				isClosed := closed
				mu.Unlock()
				if !isClosed {
					if curVal, _ := attemptW.Value().(*delta.JsonObject); curVal != nil &&
						AttemptID(jsonStr(curVal, "attempt")) == id &&
						jsonStr(curVal, "status") == "done" {
						stopped := curVal.Clone()
						stopped.Set("status", "ended")
						stopped.Set("message", messageDataToJSON(Message("stopped")))
						_ = attemptW.Set(stopped)
					}
				}
			}

			keep := func(id AttemptID, result heldCredential) {
				mu.Lock()
				if closed {
					mu.Unlock()
					return
				}
				hc := result
				hc.timer = time.AfterFunc(keptDuration, func() { drop(id, nil) })
				held[id] = &hc
				mu.Unlock()
			}

			// A replaced or removed flow stops its running attempt and can no longer supply a held credential.
			self.OnNative(flowsReg, func(call chord.NativeWatchCall[any], _ host.Ctx) *host.Handled {
				offered, _ := call.Value.(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
				mu.Lock()
				running := current
				if running != nil {
					item, ok := offered.Get(running.flow.Flow)
					if !ok || item.Value != running.flow {
						running.interrupt()
					}
				}
				var stale []AttemptID
				for id, hc := range held {
					if hc.implementation == nil {
						continue
					}
					item, ok := offered.Get(hc.flow)
					if !ok || item.Value != hc.implementation {
						stale = append(stale, id)
					}
				}
				mu.Unlock()
				if len(stale) > 0 && lifeCtx.Err() == nil {
					go func() {
						for _, id := range stale {
							if lifeCtx.Err() != nil {
								return
							}
							withdraw(id)
						}
					}()
				}
				return nil
			})

			methodOf := func(name FlowName, method string) (*CredentialFlow, error) {
				offered, _ := flowsReg.Value().(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
				item, ok := offered.Get(name)
				if !ok || item.Value == nil || !flowHasMethod(item.Value, method) {
					return nil, invalidArgsError(fmt.Sprintf("auth: %s offers no sign-in by %s", name, method))
				}
				return item.Value, nil
			}

			replacePrevious := func() {
				mu.Lock()
				prev := current
				mu.Unlock()
				if prev != nil {
					prev.end()
					t := time.NewTimer(replaceTimeout)
					select {
					case <-prev.done:
					case <-t.C:
					}
					t.Stop()
				}
				if shown, _ := attemptW.Value().(*delta.JsonObject); shown != nil {
					drop(AttemptID(jsonStr(shown, "attempt")), nil)
				}
			}

			attemptDerived := self.Derive([]any{attemptW}, func(vals []any) (delta.JsonValue, error) {
				if len(vals) == 0 {
					return nil, nil
				}
				return vals[0], nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"attempt": attemptDerived,
				},
				Methods: map[string]contracts.MethodFunction{
					"start": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						chordctx.Suspend(ctx)
						obj := args.(*delta.JsonObject)
						name := FlowName(jsonStr(obj, "flow"))
						method := jsonStr(obj, "method")
						var thingPtr *ThingID
						if rawThing, ok := obj.Value("thing").(string); ok && rawThing != "" {
							tCopy := rawThing
							thingPtr = &tCopy
						}
						browserOrigin, _ := obj.Value("browserOrigin").(string)

						res, err := runMove(moves, func() (string, error) {
							checkStart := func() (*CredentialFlow, error) {
								if err := ctx.Err(); err != nil {
									return nil, err
								}
								if err := lifeCtx.Err(); err != nil {
									return nil, err
								}
								return methodOf(name, method)
							}
							if _, err := checkStart(); err != nil {
								return "", err
							}
							replacePrevious()
							flow, err := checkStart()
							if err != nil {
								return "", err
							}

							id := AttemptID(uuid.NewString())
							running := newRunningSignIn(id, flow, lifeCtx, deadline)
							mu.Lock()
							current = running
							mu.Unlock()

							var stateMu sync.Mutex
							st := Attempt{
								Status:  "working",
								Attempt: id,
								Flow:    name,
								Method:  method,
								Thing:   thingPtr,
								Notices: []Notice{},
							}
							update := func(next Attempt) {
								st = next
								publishForAttempt(running, attemptToJSON(next))
							}
							update(st)

							go func() {
								defer close(running.done)
								defer func() {
									running.close()
									mu.Lock()
									if current == running {
										current = nil
									}
									mu.Unlock()
								}()
								select {
								case <-liveReady:
								case <-running.ctx.Done():
								}
								interaction := CredentialInteraction{
									Prompt: func(pctx context.Context, p ai.AuthPrompt) (string, error) {
										return running.ask(pctx, p, func(prompt *Prompt) {
											stateMu.Lock()
											if st.Status == "working" {
												next := st
												next.Prompt = prompt
												update(next)
											}
											stateMu.Unlock()
										})
									},
									Notify: func(ev ai.AuthEvent) {
										if running.ctx.Err() != nil {
											return
										}
										notice := noticeOf(ev)
										stateMu.Lock()
										next := st
										notices := make([]Notice, len(st.Notices)+1)
										copy(notices, st.Notices)
										notices[len(st.Notices)] = notice
										next.Notices = notices
										update(next)
										stateMu.Unlock()
									},
								}
								cred, runErr := flow.Run(running.ctx, interaction, CredentialFlowRunOptions{
									Method:        method,
									Thing:         thingPtr,
									BrowserOrigin: browserOrigin,
								})
								if runErr == nil {
									offered, _ := flowsReg.Value().(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
									item, ok := offered.Get(name)
									if !ok || item.Value != flow {
										running.interrupt()
									}
									runErr = running.ctx.Err()
								}
								if runErr != nil {
									why := running.why()
									if why == "ended" {
										return
									}
									if why == "failed" {
										reportErr(fmt.Sprintf("auth: a sign-in of %s failed", name), nameOfError(runErr))
									}
									var msg contracts.MessageData
									if why == "failed" {
										msg = failedMessage(runErr, flow)
									} else {
										msg = Message(why)
									}
									stateMu.Lock()
									notices := append([]Notice(nil), st.Notices...)
									update(Attempt{
										Status:  "ended",
										Attempt: id,
										Flow:    name,
										Method:  method,
										Thing:   thingPtr,
										Message: &msg,
										Notices: notices,
									})
									stateMu.Unlock()
									return
								}
								keep(id, heldCredential{
									flow:           name,
									thing:          thingPtr,
									credential:     cred,
									implementation: flow,
								})
								stateMu.Lock()
								update(Attempt{
									Status:  "done",
									Attempt: id,
									Flow:    name,
									Method:  method,
									Thing:   thingPtr,
									Notices: st.Notices,
								})
								stateMu.Unlock()
							}()
							return string(id), nil
						})
						if err != nil {
							return nil, err
						}
						return res, nil
					},
					"answer": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						prompt := PromptID(jsonStr(obj, "prompt"))
						val := jsonStr(obj, "value")
						mu.Lock()
						cur := current
						mu.Unlock()
						if cur == nil {
							return nil, invalidArgsError("auth: no sign-in is running")
						}
						if err := cur.answer(prompt, val); err != nil {
							return nil, err
						}
						return nil, nil
					},
					"cancel": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						chordctx.Suspend(ctx)
						id := AttemptID(jsonStr(args.(*delta.JsonObject), "attempt"))
						return runMove(moves, func() (delta.JsonValue, error) {
							publishMu.Lock()
							mu.Lock()
							if current != nil && current.attempt == id {
								current.end()
								current = nil
							}
							if hc, ok := held[id]; ok {
								hc.timer.Stop()
								delete(held, id)
							}
							isClosed := closed
							mu.Unlock()
							if !isClosed {
								if curVal, _ := attemptW.Value().(*delta.JsonObject); curVal != nil && AttemptID(jsonStr(curVal, "attempt")) == id {
									_ = attemptW.Set(nil)
								}
							}
							publishMu.Unlock()
							return nil, nil
						})
					},
					"adopt": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						chordctx.Suspend(ctx)
						obj := args.(*delta.JsonObject)
						id := AttemptID(jsonStr(obj, "attempt"))
						rawFlow, hasFlow := obj.Get("flow")
						rawThing, hasThing := obj.Get("thing")

						return runMove(moves, func() (delta.JsonValue, error) {
							mu.Lock()
							found, ok := held[id]
							mu.Unlock()
							if ok && found.implementation != nil {
								offered, _ := flowsReg.Value().(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
								item, exists := offered.Get(found.flow)
								if !exists || item.Value != found.implementation {
									withdraw(id)
									ok = false
								}
							}
							other := false
							if ok {
								if hasFlow {
									flowStr, isStr := rawFlow.(string)
									if !isStr || FlowName(flowStr) != found.flow {
										other = true
									}
								}
								if hasThing {
									if rawThing == nil {
										if found.thing != nil {
											other = true
										}
									} else if thingStr, isStr := rawThing.(string); !isStr || found.thing == nil || *found.thing != thingStr {
										other = true
									}
								}
							}
							if !ok || other {
								return nil, invalidArgsError(
									"auth: no such sign-in of this person (used or expired)",
									Message("noAttempt"),
								)
							}
							drop(id, nil)
							res := delta.JsonObjectOf(
								"flow", string(found.flow),
								"thing", thingToJSON(found.thing),
								"credential", found.credential,
							)
							if found.source != nil {
								res.Set("source", loginSourceToJSON(found.source))
							}
							return res, nil
						})
					},
					"hold": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						flow := FlowName(jsonStr(obj, "flow"))
						cred := obj.Value("credential")
						srcObj, _ := obj.Value("source").(*delta.JsonObject)
						src := parseLoginSource(srcObj)
						id := AttemptID(uuid.NewString())
						keep(id, heldCredential{
							flow:       flow,
							thing:      nil,
							credential: cred,
							source:     src,
						})
						return string(id), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Linger: &linger, Untraced: true},
	); err != nil {
		return err
	}

	return h.Serve(
		CredentialSignIn,
		host.AdmittedFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			parsed, _ := base.ParsePrincipal(principal)
			own := self.Get(CredentialSignIns, delta.JsonObjectOf("person", string(parsed.Person)))
			flowsReg := self.Registry(base.EraseRegistry(CredentialFlows))
			flowsDerived := self.Derive([]any{flowsReg}, func(vals []any) (delta.JsonValue, error) {
				offered, _ := vals[0].(*OrderedMap[FlowName, TableItem[*CredentialFlow]])
				var list []any
				if offered != nil {
					for _, item := range offered.Values() {
						if item.Value == nil || len(item.Value.Methods) == 0 {
							continue
						}
						methods := make([]any, len(item.Value.Methods))
						for i, m := range item.Value.Methods {
							methods[i] = delta.JsonObjectOf("method", m.Method, "label", messageDataToJSON(m.Label))
						}
						list = append(list, delta.JsonObjectOf("flow", string(item.Value.Flow), "methods", methods))
					}
				}
				if list == nil {
					list = []any{}
				}
				return list, nil
			})
			attemptDerived := self.Derive([]any{own.Member("attempt")}, func(vals []any) (delta.JsonValue, error) {
				if len(vals) == 0 {
					return nil, nil
				}
				return vals[0], nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"flows":   flowsDerived,
					"attempt": attemptDerived,
				},
				Methods: map[string]contracts.MethodFunction{
					"start": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return own.Call("start", args, ctx)
					},
					"answer": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return own.Call("answer", args, ctx)
					},
					"cancel": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return own.Call("cancel", args, ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPerson},
	)
}

func admitPerson(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
	parsed, ok := base.ParsePrincipal(principal)
	if ok && parsed.Kind == "person" {
		return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
	}
	return host.Expose(state.NewConstant(host.Deny("auth: only a person signs in here", Message("noAttempt")))), nil
}

func failedMessage(err error, flow *CredentialFlow) contracts.MessageData {
	why := ""
	if err != nil {
		why = strings.TrimSpace(err.Error())
	}
	if flow.Failures != FailuresOwn {
		return Message("failedPiAi", PublicText(why))
	}
	if why == "" {
		return Message("failed")
	}
	return Message("failedWith", why)
}

var allowedModelsErrorCodes = map[ai.ModelsErrorCode]bool{
	ai.ModelsErrorModelSource:     true,
	ai.ModelsErrorModelValidation: true,
	ai.ModelsErrorProvider:        true,
	ai.ModelsErrorStream:          true,
	ai.ModelsErrorAuth:            true,
	ai.ModelsErrorOAuth:           true,
}

func nameOfError(err error) string {
	var me *ai.ModelsError
	if errors.As(err, &me) && me != nil && allowedModelsErrorCodes[me.Code] {
		return fmt.Sprintf("ModelsError(%s)", me.Code)
	}
	return "an error"
}

func flowHasMethod(f *CredentialFlow, method string) bool {
	for _, m := range f.Methods {
		if m.Method == method {
			return true
		}
	}
	return false
}

func promptOf(input ai.AuthPrompt) Prompt {
	id := PromptID(uuid.NewString())
	switch p := input.(type) {
	case ai.AuthSelectPrompt:
		opts := make([]SelectOption, len(p.Options))
		for i, o := range p.Options {
			opts[i] = SelectOption{Option: o.ID, Label: o.Label, Description: o.Description}
		}
		return Prompt{Prompt: id, Type: "select", Message: p.Message, Options: opts}
	case ai.AuthTextPrompt:
		return Prompt{Prompt: id, Type: "text", Message: p.Message, Placeholder: p.Placeholder}
	case ai.AuthSecretPrompt:
		return Prompt{Prompt: id, Type: "secret", Message: p.Message, Placeholder: p.Placeholder}
	case ai.AuthManualCodePrompt:
		return Prompt{Prompt: id, Type: "manual_code", Message: p.Message, Placeholder: p.Placeholder}
	default:
		return Prompt{Prompt: id, Type: input.Type()}
	}
}

func noticeOf(ev ai.AuthEvent) Notice {
	switch e := ev.(type) {
	case ai.AuthInfoEvent:
		links := make([]NoticeLink, len(e.Links))
		for i, l := range e.Links {
			links[i] = NoticeLink{URL: l.URL, Label: l.Label}
		}
		return Notice{Type: "info", Message: e.Message, Links: links}
	case ai.AuthURLEvent:
		return Notice{Type: "auth_url", URL: e.URL, Instructions: e.Instructions}
	case ai.AuthDeviceCodeEvent:
		return Notice{
			Type:             "device_code",
			UserCode:         e.UserCode,
			VerificationURI:  e.VerificationURI,
			IntervalSeconds:  e.IntervalSeconds,
			ExpiresInSeconds: e.ExpiresInSeconds,
		}
	case ai.AuthProgressEvent:
		return Notice{Type: "progress", Message: e.Message}
	default:
		return Notice{Type: ev.Type()}
	}
}

func promptToJSON(p *Prompt) delta.JsonValue {
	if p == nil {
		return nil
	}
	obj := delta.JsonObjectOf(
		"prompt", string(p.Prompt),
		"type", p.Type,
		"message", p.Message,
	)
	if p.Type == "select" {
		opts := make([]any, len(p.Options))
		for i, o := range p.Options {
			oObj := delta.JsonObjectOf("option", o.Option, "label", o.Label)
			if o.Description != "" {
				oObj.Set("description", o.Description)
			}
			opts[i] = oObj
		}
		obj.Set("options", opts)
	} else if p.Placeholder != "" {
		obj.Set("placeholder", p.Placeholder)
	}
	return obj
}

func noticeToJSON(n Notice) *delta.JsonObject {
	obj := delta.JsonObjectOf("type", n.Type)
	switch n.Type {
	case "info":
		obj.Set("message", n.Message)
		if len(n.Links) > 0 {
			links := make([]any, len(n.Links))
			for i, l := range n.Links {
				lObj := delta.JsonObjectOf("url", l.URL)
				if l.Label != "" {
					lObj.Set("label", l.Label)
				}
				links[i] = lObj
			}
			obj.Set("links", links)
		}
	case "auth_url":
		obj.Set("url", n.URL)
		if n.Instructions != "" {
			obj.Set("instructions", n.Instructions)
		}
	case "device_code":
		obj.Set("userCode", n.UserCode)
		obj.Set("verificationUri", n.VerificationURI)
		if n.IntervalSeconds != nil {
			obj.Set("intervalSeconds", *n.IntervalSeconds)
		}
		if n.ExpiresInSeconds != nil {
			obj.Set("expiresInSeconds", *n.ExpiresInSeconds)
		}
	case "progress":
		obj.Set("message", n.Message)
	}
	return obj
}

func thingToJSON(thing *ThingID) any {
	if thing == nil {
		return nil
	}
	return *thing
}

func attemptToJSON(a Attempt) *delta.JsonObject {
	notices := make([]any, len(a.Notices))
	for i, n := range a.Notices {
		notices[i] = noticeToJSON(n)
	}
	obj := delta.JsonObjectOf(
		"status", a.Status,
		"attempt", string(a.Attempt),
		"flow", string(a.Flow),
		"method", a.Method,
		"thing", thingToJSON(a.Thing),
		"notices", notices,
	)
	switch a.Status {
	case "working":
		obj.Set("prompt", promptToJSON(a.Prompt))
	case "ended":
		if a.Message != nil {
			obj.Set("message", messageDataToJSON(*a.Message))
		}
	}
	return obj
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}
