package card

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// canonicalActionCard has every field set. The golden file, the JSON Schema, and
// the TypeScript types are all compared with it.
func canonicalActionCard() ActionCard {
	return ActionCard{
		ID:             "REQ-42",
		Kind:           "purchase.payment",
		Severity:       SeverityWarning,
		Title:          "Pay 750,000 to Vendor X",
		Facts:          []string{"Amount: 750,000", "Vendor: X", "Budget line: maintenance"},
		Verbs:          []Verb{VerbBless, VerbHold, VerbReject},
		IdempotencyKey: "REQ-42",
		ExpiresAt:      time.Date(2026, 7, 3, 8, 0, 0, 0, time.UTC),
		Audit:          Audit{By: "purchasing-agent", At: time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC), Surface: "web"},
		SpokenTwin:     "Approve the 750 thousand payment to Vendor X?",
	}
}

// TestActionCardValidate: a full card and a minimal card pass, and each broken
// rule is refused.
func TestActionCardValidate(t *testing.T) {
	if err := canonicalActionCard().Validate(); err != nil {
		t.Fatalf("canonical card must validate: %v", err)
	}
	// The spoken twin and expiry are optional; facts may be absent.
	minimal := ActionCard{
		ID: "R-1", Kind: "k", Severity: SeverityInfo, Title: "t",
		Verbs: []Verb{VerbBless}, IdempotencyKey: "R-1",
		Audit: Audit{By: "asst", At: time.Date(2026, 7, 2, 8, 0, 0, 0, time.UTC)},
	}
	if err := minimal.Validate(); err != nil {
		t.Fatalf("minimal card must validate: %v", err)
	}

	cases := map[string]func(a *ActionCard){
		"no id":             func(a *ActionCard) { a.ID = "" },
		"no kind":           func(a *ActionCard) { a.Kind = "" },
		"unknown severity":  func(a *ActionCard) { a.Severity = "panic" },
		"no title":          func(a *ActionCard) { a.Title = "" },
		"four facts":        func(a *ActionCard) { a.Facts = []string{"1", "2", "3", "4"} },
		"no verbs":          func(a *ActionCard) { a.Verbs = nil },
		"unknown verb":      func(a *ActionCard) { a.Verbs = []Verb{"transfer-everything"} },
		"duplicate verb":    func(a *ActionCard) { a.Verbs = []Verb{VerbBless, VerbBless} },
		"no idempotencyKey": func(a *ActionCard) { a.IdempotencyKey = "" },
		"no audit.by":       func(a *ActionCard) { a.Audit.By = "" },
		"zero audit.at":     func(a *ActionCard) { a.Audit.At = time.Time{} },
	}
	for name, corrupt := range cases {
		a := canonicalActionCard()
		corrupt(&a)
		if err := a.Validate(); !errors.Is(err, ErrInvalidActionCard) {
			t.Fatalf("%s: want ErrInvalidActionCard, got %v", name, err)
		}
	}
}

func TestAllSeveritiesIsClosed(t *testing.T) {
	got := AllSeverities()
	if len(got) != 3 || got[0] != SeverityInfo || got[1] != SeverityWarning || got[2] != SeverityCritical {
		t.Fatalf("AllSeverities() = %v, want [info warning critical]", got)
	}
}

// compact removes JSON whitespace, so that only names, values, and order count.
func compact(t *testing.T, raw []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		t.Fatalf("compact: %v", err)
	}
	return buf.String()
}

// TestCanonicalCardMatchesGolden: a change to a field name, a value, or the field
// order fails here, as a reminder to change the schema and the types too.
func TestCanonicalCardMatchesGolden(t *testing.T) {
	golden, err := os.ReadFile("../schema/card.golden.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	got, err := json.MarshalIndent(canonicalActionCard(), "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if compact(t, got) != compact(t, golden) {
		t.Fatalf("canonical ActionCard drifted from schema/card.golden.json\n got: %s\nwant: %s", got, golden)
	}
}

// TestGoldenRoundTripsToCanonicalCard: reading the golden file gives back the same
// card.
func TestGoldenRoundTripsToCanonicalCard(t *testing.T) {
	golden, err := os.ReadFile("../schema/card.golden.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var got ActionCard
	if err := json.Unmarshal(golden, &got); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}
	if want := canonicalActionCard(); !reflect.DeepEqual(got, want) {
		t.Fatalf("golden round-trip mismatch\n got: %+v\nwant: %+v", got, want)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("round-tripped card must validate: %v", err)
	}
}

// keysOf returns the keys of a JSON object as a set.
func keysOf(m map[string]any) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

// TestSchemaCoversEveryWireField compares the schema with the golden card, which
// has every field, and with the Go lists of verbs and severities. It does not run a
// JSON Schema validator, because the library has no dependencies.
func TestSchemaCoversEveryWireField(t *testing.T) {
	rawSchema, err := os.ReadFile("../schema/card.schema.json")
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	var schema struct {
		Properties           map[string]any `json:"properties"`
		Required             []string       `json:"required"`
		AdditionalProperties bool           `json:"additionalProperties"`
	}
	if err := json.Unmarshal(rawSchema, &schema); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if schema.AdditionalProperties {
		t.Fatalf("additionalProperties must be false")
	}

	rawGolden, err := os.ReadFile("../schema/card.golden.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var golden map[string]any
	if err := json.Unmarshal(rawGolden, &golden); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}

	goldenKeys, schemaKeys := keysOf(golden), keysOf(schema.Properties)
	for k := range goldenKeys {
		if !schemaKeys[k] {
			t.Errorf("wire field %q missing from card.schema.json properties", k)
		}
	}
	for k := range schemaKeys {
		if !goldenKeys[k] {
			t.Errorf("schema property %q not exercised by the golden card", k)
		}
	}
	for _, k := range schema.Required {
		if !goldenKeys[k] {
			t.Errorf("schema requires %q which the golden card does not carry", k)
		}
	}

	auditSchema, ok := schema.Properties["audit"].(map[string]any)
	if !ok {
		t.Fatalf("schema has no audit object")
	}
	auditProps, ok := auditSchema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("audit schema has no properties")
	}
	goldenAudit, ok := golden["audit"].(map[string]any)
	if !ok {
		t.Fatalf("golden has no audit object")
	}
	for k := range keysOf(goldenAudit) {
		if _, ok := auditProps[k]; !ok {
			t.Errorf("audit field %q missing from the schema's audit properties", k)
		}
	}

	enumOf := func(prop string, path ...string) []any {
		node, ok := schema.Properties[prop].(map[string]any)
		if !ok {
			t.Fatalf("schema property %q missing", prop)
		}
		for _, p := range path {
			node, ok = node[p].(map[string]any)
			if !ok {
				t.Fatalf("schema property %q has no %q", prop, p)
			}
		}
		enum, ok := node["enum"].([]any)
		if !ok {
			t.Fatalf("schema property %q carries no enum", prop)
		}
		return enum
	}
	verbEnum := enumOf("verbs", "items")
	if len(verbEnum) != len(AllVerbs()) {
		t.Fatalf("schema verb enum %v does not match AllVerbs %v", verbEnum, AllVerbs())
	}
	for i, v := range AllVerbs() {
		if verbEnum[i] != string(v) {
			t.Errorf("schema verb enum[%d] = %v, want %q", i, verbEnum[i], v)
		}
	}
	sevEnum := enumOf("severity")
	if len(sevEnum) != len(AllSeverities()) {
		t.Fatalf("schema severity enum %v does not match AllSeverities %v", sevEnum, AllSeverities())
	}
	for i, s := range AllSeverities() {
		if sevEnum[i] != string(s) {
			t.Errorf("schema severity enum[%d] = %v, want %q", i, sevEnum[i], s)
		}
	}
}

// TestTSTypesMentionEveryWireField: every field, verb, and severity must appear in
// card.ts.
func TestTSTypesMentionEveryWireField(t *testing.T) {
	raw, err := os.ReadFile("../schema/card.ts")
	if err != nil {
		t.Fatalf("read card.ts: %v", err)
	}
	ts := string(raw)
	if !strings.Contains(ts, "ActionCard") {
		t.Fatalf("card.ts must declare the ActionCard type")
	}

	rawGolden, err := os.ReadFile("../schema/card.golden.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var golden map[string]any
	if err := json.Unmarshal(rawGolden, &golden); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}
	for k := range golden {
		if !strings.Contains(ts, k) {
			t.Errorf("wire field %q missing from card.ts", k)
		}
	}
	if audit, ok := golden["audit"].(map[string]any); ok {
		for k := range audit {
			if !strings.Contains(ts, k) {
				t.Errorf("audit field %q missing from card.ts", k)
			}
		}
	}
	for _, v := range AllVerbs() {
		if !strings.Contains(ts, `"`+string(v)+`"`) {
			t.Errorf("verb literal %q missing from card.ts", v)
		}
	}
	for _, s := range AllSeverities() {
		if !strings.Contains(ts, `"`+string(s)+`"`) {
			t.Errorf("severity literal %q missing from card.ts", s)
		}
	}
}
