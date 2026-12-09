package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// KindDef describes one widget kind Silo knows how to draw: its default board
// width, whether a chat can show it standalone (show_widget / .widget.json),
// and an optional server-side validator for its data payload.
type KindDef struct {
	DefaultSize string
	Showable    bool
	Validate    func(data string) error
}

// KindRegistry is the single source of truth for Dashboard and chat widget kinds.
var KindRegistry = map[string]KindDef{
	"note":      {DefaultSize: "l", Showable: false},
	"stat":      {DefaultSize: "s", Showable: true},
	"chart":     {DefaultSize: "m", Showable: true},
	"list":      {DefaultSize: "m", Showable: true},
	"table":     {DefaultSize: "m", Showable: true},
	"timeline":  {DefaultSize: "m", Showable: true},
	"status":    {DefaultSize: "m", Showable: true},
	"checklist": {DefaultSize: "m", Showable: false},
	"progress":  {DefaultSize: "s", Showable: true},
	"ideas":     {DefaultSize: "m", Showable: false},
	"app":       {DefaultSize: "m", Showable: false},
	MapKind:     {DefaultSize: "l", Showable: true, Validate: checkMapData},
	"kv":        {DefaultSize: "m", Showable: true, Validate: checkKVData},
	"breakdown": {DefaultSize: "m", Showable: true, Validate: checkBreakdownData},
	"compare":   {DefaultSize: "l", Showable: true, Validate: checkCompareData},
}

// Kinds are the widgets Silo knows how to draw, with the size a new one of
// that kind takes when the Bot names none. Derived from KindRegistry.
var Kinds = func() map[string]string {
	out := make(map[string]string, len(KindRegistry))
	for k, d := range KindRegistry {
		out[k] = d.DefaultSize
	}
	return out
}()

// ShownKinds are the widget kinds a chat can show: the ones that are only a
// drawing of their data. Derived from KindRegistry.
var ShownKinds = func() map[string]bool {
	out := make(map[string]bool, len(KindRegistry))
	for k, d := range KindRegistry {
		if d.Showable {
			out[k] = true
		}
	}
	return out
}()

// kindNames are the widget kinds, sorted.
func kindNames() []string {
	out := make([]string, 0, len(KindRegistry))
	for k := range KindRegistry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func shownNames() []string {
	out := make([]string, 0, len(ShownKinds))
	for k := range ShownKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// checkData runs the kind's registered validator, refusing data a kind cannot
// draw in words the Bot can act on.
func checkData(kind, data string) error {
	if def, ok := KindRegistry[kind]; ok && def.Validate != nil {
		return def.Validate(data)
	}
	return nil
}

func checkKVData(data string) error {
	var m struct {
		Items    []json.RawMessage `json:"items"`
		Sections []struct {
			Items []json.RawMessage `json:"items"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return errors.New("kv data must be an object with items or sections")
	}
	n := len(m.Items)
	for _, s := range m.Sections {
		n += len(s.Items)
	}
	if n == 0 {
		return errors.New("kv needs at least one item in items: [{label, value}] or sections: [{title?, items: [...]}]")
	}
	return nil
}

func checkBreakdownData(data string) error {
	var m struct {
		Items []struct {
			Label string   `json:"label"`
			Value *float64 `json:"value"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return errors.New("breakdown data must be an object with items: [{label, value}]")
	}
	if len(m.Items) == 0 {
		return errors.New("breakdown needs at least one item in items: [{label, value, tone?, detail?}]")
	}
	for i, it := range m.Items {
		if strings.TrimSpace(it.Label) == "" {
			return fmt.Errorf("breakdown item %d needs a label", i+1)
		}
		if it.Value == nil || *it.Value < 0 {
			return fmt.Errorf("breakdown item %d (%q) needs a non-negative numeric value", i+1, it.Label)
		}
	}
	return nil
}

func checkCompareData(data string) error {
	var m struct {
		Options []struct {
			Name string `json:"name"`
		} `json:"options"`
		Rows []struct {
			Label  string `json:"label"`
			Values []any  `json:"values"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		return errors.New("compare data must be an object with options and rows")
	}
	if len(m.Options) < 2 {
		return errors.New("compare needs at least 2 options: [{name, subtitle?, verdict?, highlight?}]")
	}
	if len(m.Options) > 6 {
		return errors.New("compare takes at most 6 options")
	}
	for i, o := range m.Options {
		if strings.TrimSpace(o.Name) == "" {
			return fmt.Errorf("compare option %d needs a name", i+1)
		}
	}
	if len(m.Rows) == 0 {
		return errors.New("compare needs at least one row in rows: [{label, values: [...]}]")
	}
	return nil
}
