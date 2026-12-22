package permit

import (
	"reflect"
	"testing"
)

// TestNobodyElseCanMakeAPermit: with only exported fields, another module could
// pass an unnamed struct with the same fields and skip package policy.
func TestNobodyElseCanMakeAPermit(t *testing.T) {
	p := reflect.TypeFor[Permit]()
	if p.NumField() == 0 {
		t.Fatal("a Permit needs a field")
	}
	for i := range p.NumField() {
		if p.Field(i).IsExported() {
			t.Errorf("field %s is exported", p.Field(i).Name)
		}
	}
}
