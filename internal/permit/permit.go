// Package permit carries a policy decision from package policy to package card. It
// is internal and its fields are unexported, so code outside this module cannot
// make a Permit.
package permit

import "time"

// Permit allows one approval with no person. The zero Permit allows nothing.
type Permit struct {
	line    string
	silence bool
	window  time.Duration
}

// Auto permits an approval at once, because of the given policy line.
func Auto(line string) Permit { return Permit{line: line} }

// Silence permits an approval once the veto window has passed.
func Silence(line string, window time.Duration) Permit {
	return Permit{line: line, silence: true, window: window}
}

// Terms returns the policy line, whether the approval is by silence, and if so
// the veto window.
func (p Permit) Terms() (line string, silence bool, window time.Duration) {
	return p.line, p.silence, p.window
}
