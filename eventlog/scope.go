package eventlog

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidScope is returned by NewScope when the organization is empty. Check
// for it with errors.Is.
var ErrInvalidScope = errors.New("eventlog: invalid scope")

// Scope says whose data an entry is: an organization and, if wanted, a unit
// inside it. An organization-level scope and a unit's scope are separate, so
// neither sees the other's entries.
type Scope struct {
	OrganizationID string // required
	SubTenantID    string // optional
}

// NewScope returns a Scope, or an error if org is empty.
func NewScope(org, subTenant string) (Scope, error) {
	s := Scope{OrganizationID: org, SubTenantID: subTenant}
	if !s.Valid() {
		return Scope{}, fmt.Errorf("%w: OrganizationID required", ErrInvalidScope)
	}
	return s, nil
}

// Valid reports whether the organization is set.
func (s Scope) Valid() bool { return strings.TrimSpace(s.OrganizationID) != "" }
