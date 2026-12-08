package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"silo.agent/internal/app/setup"
	"silo.agent/internal/builtin"
	"silo.agent/internal/catalog"
	"silo.agent/internal/db"
	"silo.agent/internal/mcpbridge"
	"silo.agent/internal/textx"
)

// The kinds of offer this domain owns.
const (
	OfferLibrary = "connector"
	OfferCustom  = "custom_connector"
	// OfferCustomRule is the bot.<rule> an offer of a custom connector is
	// gated by, so an owner (or a Workspace, or the operator) can have a Bot
	// never propose one.
	OfferCustomRule = "offer_custom_connector"
)

// formOptions are the add form's own settings a Bot may fill in.
var formOptions = map[string]func(string) bool{
	"name":              setup.AnyText,
	"expose_completion": setup.IsBool,
	"default_mode":      setup.OneOf("allow", "ask", "deny"),
}

// Offerings are what a Bot may offer its owner to add from this domain: a
// connector of the library, and one of its own proposing.
func (s *Service) Offerings() []setup.Offering {
	return []setup.Offering{
		{Kind: OfferLibrary, Target: "a library connector's identifier (email, calendar, github, …)", Resolve: s.offerLibrary},
		{Kind: OfferCustom, Target: "a name for the connector", Rule: OfferCustomRule, Resolve: offerCustom},
	}
}

// offerLibrary is a library preset: the Bot fills in the form's options and
// a built-in's plain fields, never a secret or an address.
func (s *Service) offerLibrary(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
	var c db.Connector
	s.db.Where("kind = ? AND identifier = ?", catalog.KindLibrary, target).Limit(1).Find(&c)
	if c.ID == "" {
		var names []string
		s.db.Model(&db.Connector{}).Where("kind = ? AND identifier <> ''", catalog.KindLibrary).Order("identifier").Limit(40).Pluck("identifier", &names)
		return "", nil, fmt.Errorf("no connector %q in the library; use a library identifier such as %s (for a server that is not in the library, offer kind %s)", target, strings.Join(names, ", "), OfferCustom)
	}
	plain := map[string]bool{}
	if d, ok := builtin.Lookup(c.Builtin); ok && c.Builtin != "" {
		for _, f := range d.Descriptor().Fields {
			if f.Type != builtin.FieldSecret && !setup.AddressField(f.Key) {
				plain[f.Key] = true
			}
		}
	}
	values, err := setup.Fill(raw, func(k string) (func(string) bool, bool) {
		if check := formOptions[k]; check != nil {
			return check, true
		}
		return nil, plain[k]
	})
	return c.Name, values, err
}

const (
	customArgs    = 16
	customArgMax  = 200
	customURLMax  = 500
	customNeeds   = 12
	customTextMax = 300
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)

// offerCustom is a connector the Bot proposes itself: an MCP server by its
// address, or one run as a package with npx or uvx. Unlike a library offer
// the address is the Bot's word, so nothing here is hidden: the card and the
// form show the owner the address or the whole command, and the names of the
// credentials the server wants (needs), whose values only the owner types.
func offerCustom(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
	name := textx.ClipRunes(oneLine(target), 60)
	if name == "" {
		return "", nil, errors.New("target is the connector's name")
	}
	values := map[string]string{}
	str := func(k string) string {
		v, _ := raw[k].(string)
		return strings.TrimSpace(v)
	}
	list := func(k string) ([]string, error) {
		switch v := raw[k].(type) {
		case nil:
			return nil, nil
		case []any:
			out := make([]string, 0, len(v))
			for _, x := range v {
				sv, ok := x.(string)
				if !ok {
					return nil, fmt.Errorf("%s is a list of strings", k)
				}
				out = append(out, sv)
			}
			return out, nil
		}
		return nil, fmt.Errorf("%s is a list of strings", k)
	}
	for k := range raw {
		switch k {
		case "url", "command", "args", "needs", "description", "default_mode", "expose_completion":
		default:
			return "", nil, fmt.Errorf("%s cannot be filled in: a custom connector takes url, or command and args, and needs, description, default_mode, expose_completion", k)
		}
	}
	address, command := str("url"), str("command")
	switch {
	case address != "" && command != "":
		return "", nil, errors.New("give url (a server reached over HTTP) or command (one run as a package), not both")
	case address != "":
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return "", nil, fmt.Errorf("url %q is not an http(s) address", address)
		}
		if u.User != nil {
			return "", nil, errors.New("url must not carry a user or password: name the credential in needs and the owner types it")
		}
		if len(address) > customURLMax {
			return "", nil, errors.New("url is too long")
		}
		values["transport"], values["url"] = "http", u.String()
	case command != "":
		if command != "npx" && command != "uvx" {
			return "", nil, errors.New(`command is "npx" (a Node package) or "uvx" (a Python package): those are what a connector's sidecar runs`)
		}
		if err := mcpbridge.ValidCommand(command); err != nil {
			return "", nil, err
		}
		args, err := list("args")
		if err != nil {
			return "", nil, err
		}
		if len(args) == 0 || len(args) > customArgs {
			return "", nil, fmt.Errorf("args names the package and its arguments, 1 to %d of them", customArgs)
		}
		for _, a := range args {
			if a == "" || len(a) > customArgMax || strings.IndexFunc(a, unicode.IsControl) >= 0 {
				return "", nil, fmt.Errorf("argument %q is empty, too long or has control characters", textx.ClipRunes(a, 40))
			}
		}
		packed, _ := json.Marshal(args)
		values["transport"], values["command"], values["args"] = "stdio", command, string(packed)
	default:
		return "", nil, errors.New("give url (a server reached over HTTP) or command with args (npx or uvx and the package)")
	}
	needs, err := list("needs")
	if err != nil {
		return "", nil, err
	}
	if len(needs) > customNeeds {
		return "", nil, fmt.Errorf("needs names at most %d credentials", customNeeds)
	}
	for _, n := range needs {
		if !envName.MatchString(n) {
			return "", nil, fmt.Errorf("needs holds names only (GITHUB_TOKEN, Authorization), never a value: %q is not one", textx.ClipRunes(n, 40))
		}
	}
	if len(needs) > 0 {
		packed, _ := json.Marshal(needs)
		values["needs"] = string(packed)
	}
	if d := textx.ClipRunes(oneLine(str("description")), customTextMax); d != "" {
		values["description"] = d
	}
	for _, k := range []string{"default_mode", "expose_completion"} {
		v := strings.TrimSpace(fmt.Sprint(raw[k]))
		if raw[k] == nil || v == "" {
			continue
		}
		if !formOptions[k](v) {
			return "", nil, fmt.Errorf("%s cannot be %q", k, v)
		}
		values[k] = v
	}
	return name, values, nil
}

// oneLine is s on one line, with no control characters: it is a Bot's text
// shown as a name.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\n' }), " ")
}
