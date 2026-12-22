// Package rulebook is the root of a small library for software agents that must
// ask before they act. A person approves what the agent wants to do, inside
// written limits, and every step is recorded. The code is in the packages below:
//
//	card      one action waiting for a decision, and its history
//	policy    the written limits: who must agree to what
//	eventlog  the audit trail across many cards
//	promise   commitments with deadlines
//	schema    the JSON form of a card
//
// The library uses only the standard library, does no input or output, and never
// reads the clock. README.md has an example, and RULEBOOK.md lists the rules the
// code keeps and what it leaves to the host application.
package rulebook
