package config

import (
	"encoding/json"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The schema is hand-written beside the structs, and this is what keeps that
// honest: every yaml tag and every claimed key appears as a schema property,
// and no schema property names a field that does not exist. A field added
// without a schema entry fails here rather than silently completing to
// nothing in the operator's editor.
func TestSchemaCoversEveryClaimedKey(t *testing.T) {
	s := Schema()
	defs, ok := s["$defs"].(map[string]any)
	if !ok {
		t.Fatal("schema has no $defs")
	}
	compare(t, "root", propNames(t, s), yamlTags(t, reflect.TypeOf(Config{})))
	hooks := schemaHooks(t, s)
	compare(t, "hooks", propNames(t, hooks), yamlTags(t, reflect.TypeOf(Hooks{})))
	compare(t, "hooks.rules", propNames(t, hooksBlock(t, hooks, "rules")), yamlTags(t, reflect.TypeOf(HookRules{})))
	compare(t, "hooks.plans", propNames(t, hooksBlock(t, hooks, "plans")), yamlTags(t, reflect.TypeOf(HookPlans{})))
	compare(t, "hooks.prices", propNames(t, hooksPrice(t, hooks)), yamlTags(t, reflect.TypeOf(Price{})))
	compare(t, "dashboard", propNames(t, s["properties"].(map[string]any)["dashboard"].(map[string]any)),
		yamlTags(t, reflect.TypeOf(Dashboard{})))
	compare(t, "tile", propNames(t, defs["tile"].(map[string]any)),
		yamlTags(t, reflect.TypeOf(Tile{})))
	compare(t, "view", propNames(t, defs["view"].(map[string]any)),
		yamlTags(t, reflect.TypeOf(View{})))
	compare(t, "section", propNames(t, defs["section"].(map[string]any)),
		yamlTags(t, reflect.TypeOf(DashboardSection{})))
	compare(t, "profile", propNames(t, defs["profile"].(map[string]any)), sortedKeys(profileKeys))
	compare(t, "connection", propNames(t, defs["connection"].(map[string]any)), sortedKeys(connectionKeys))
}

func schemaHooks(t *testing.T, s map[string]any) map[string]any {
	t.Helper()
	hooks, ok := s["properties"].(map[string]any)["hooks"].(map[string]any)
	if !ok {
		t.Fatal("schema has no hooks block")
	}
	return hooks
}

func hooksBlock(t *testing.T, hooks map[string]any, name string) map[string]any {
	t.Helper()
	block, ok := hooks["properties"].(map[string]any)[name].(map[string]any)
	if !ok {
		t.Fatalf("schema has no hooks.%s block", name)
	}
	return block
}

// hooksPrice is what each value of hooks.prices may say: the object the map's
// additionalProperties holds, one price for one model.
func hooksPrice(t *testing.T, hooks map[string]any) map[string]any {
	t.Helper()
	price, ok := hooksBlock(t, hooks, "prices")["additionalProperties"].(map[string]any)
	if !ok {
		t.Fatal("hooks.prices does not say what a model's price is")
	}
	return price
}

// The prices are a map keyed by whatever model name the operator writes, so
// the schema describes them by what each value holds: five dollar figures,
// none of them negative, and no other key.
func TestSchemaDescribesAModelsPrice(t *testing.T) {
	price := hooksPrice(t, schemaHooks(t, Schema()))
	if price["type"] != "object" || price["additionalProperties"] != false {
		t.Errorf("a price is %v, want a closed object", price)
	}
	for _, name := range []string{"input", "output", "cache_read", "cache_write", "cache_write_1h"} {
		p, ok := price["properties"].(map[string]any)[name].(map[string]any)
		if !ok || p["type"] != "number" || p["minimum"] != 0 {
			t.Errorf("price.%s is %v, want a number from 0", name, p)
		}
	}
	plans := hooksBlock(t, schemaHooks(t, Schema()), "plans")
	copilot := plans["properties"].(map[string]any)["copilot"].(map[string]any)
	pattern, _ := copilot["pattern"].(string)
	re := regexp.MustCompile(pattern)
	for text, want := range map[string]bool{
		"1000 credits": true, "1 credit": true, "300 requests": true, "1 request": true,
		"1,000 credits": false, "1000": false, "1000 tokens": false,
	} {
		if re.MatchString(text) != want {
			t.Errorf("the copilot pattern %q matches %q = %v, want %v", pattern, text, !want, want)
		}
	}
}

// Every property carries a description — the hover text is the reason the
// schema exists, so a bare type is a field the editor cannot explain.
func TestEverySchemaPropertyIsDescribed(t *testing.T) {
	s := Schema()
	blocks := map[string]map[string]any{"root": s}
	for name, def := range s["$defs"].(map[string]any) {
		blocks[name] = def.(map[string]any)
	}
	blocks["dashboard"] = s["properties"].(map[string]any)["dashboard"].(map[string]any)
	hooks := schemaHooks(t, s)
	blocks["hooks"] = hooks
	blocks["hooks.rules"] = hooksBlock(t, hooks, "rules")
	blocks["hooks.plans"] = hooksBlock(t, hooks, "plans")
	blocks["hooks.prices"] = hooksPrice(t, hooks)
	for block, m := range blocks {
		for name, raw := range m["properties"].(map[string]any) {
			p, ok := raw.(map[string]any)
			if !ok {
				t.Errorf("%s.%s is not an object", block, name)
				continue
			}
			if d, _ := p["description"].(string); strings.TrimSpace(d) == "" {
				t.Errorf("%s.%s has no description", block, name)
			}
		}
	}
}

// The profile-name pattern is the loader's own regex, not a copy of it.
func TestSchemaProfileNamesUseTheLoadersOwnPattern(t *testing.T) {
	s := Schema()
	profiles := s["properties"].(map[string]any)["profiles"].(map[string]any)
	got := profiles["propertyNames"].(map[string]any)["pattern"]
	if got != profileName.String() {
		t.Errorf("schema pattern %q, loader pattern %q", got, profileName.String())
	}
}

// The whole schema survives a JSON round trip — what `rta config schema`
// prints is what an editor parses.
func TestSchemaMarshals(t *testing.T) {
	b, err := json.Marshal(Schema())
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Errorf("$schema = %v", back["$schema"])
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func propNames(t *testing.T, block map[string]any) []string {
	t.Helper()
	props, ok := block["properties"].(map[string]any)
	if !ok {
		t.Fatalf("block has no properties: %v", block)
	}
	out := make([]string, 0, len(props))
	for k := range props {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// yamlTags lists a struct's yaml key names, unexported fields skipped —
// they are loader bookkeeping (trusted, unknown), not file keys.
func yamlTags(t *testing.T, typ reflect.Type) []string {
	t.Helper()
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if tag == "" || tag == "-" {
			t.Fatalf("%s.%s has no yaml tag", typ.Name(), f.Name)
		}
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

func compare(t *testing.T, block string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s schema properties = %v, structs/claimed keys say %v — "+
			"a field and its schema entry must arrive together", block, got, want)
	}
}
