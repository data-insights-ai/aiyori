// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package runs

import "context"

// passAll is the chain of an Answerer without hooks (tests).
type passAll struct{}

func (passAll) Offers(string) bool                                    { return true }
func (passAll) Request(HookCall) Verdict                              { return Verdict{Outcome: OutcomePass} }
func (passAll) Response(_ HookCall, t []string) ([]string, []Applied) { return t, nil }
func (passAll) Gate(string) Gate                                      { return Gate{} }
func (passAll) Levels(HookCall) []Level                               { return nil }
func (passAll) Unattended(string) bool                                { return false }
func (p passAll) Current(context.Context) (Chain, error)              { return p, nil }

// NoHooks runs no hook: every call passes (a run built without Hooks).
type NoHooks struct{}

// Chain implements Hooks with a chain that lets every call pass.
func (NoHooks) Chain(context.Context, RunScope) (Chain, error) { return passAll{}, nil }
