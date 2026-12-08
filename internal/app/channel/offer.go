package channel

import (
	"fmt"
	"sort"
	"strings"

	"silo.agent/internal/app/setup"
	"silo.agent/internal/channels"
	"silo.agent/internal/db"
)

// OfferKind is the kind of offer this domain owns.
const OfferKind = "channel"

var offerOptions = map[string]func(string) bool{
	"name":    setup.AnyText,
	"inbound": setup.IsBool,
	"enabled": setup.IsBool,
	"prompt":  setup.AnyText,
}

// Offerings is a channel as something a Bot may offer its owner to add: an
// adapter, with the form's options and the adapter's plain fields filled in.
func (s *Service) Offerings() []setup.Offering {
	return []setup.Offering{{
		Kind: OfferKind, Target: "a channel adapter (" + strings.Join(adapterSlugs(), ", ") + ")",
		Resolve: func(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
			ad, ok := channels.Lookup(target)
			if !ok {
				return "", nil, fmt.Errorf("no channel adapter %q; there are %s", target, strings.Join(adapterSlugs(), ", "))
			}
			d := ad.Descriptor()
			plain := map[string]bool{}
			for _, f := range d.Fields {
				if f.Type != channels.FieldSecret && !setup.AddressField(f.Key) {
					plain[f.Key] = true
				}
			}
			values, err := setup.Fill(raw, func(k string) (func(string) bool, bool) {
				if check := offerOptions[k]; check != nil {
					return check, true
				}
				return nil, plain[k]
			})
			return d.Name, values, err
		},
	}}
}

func adapterSlugs() []string {
	var out []string
	for _, d := range channels.Descriptors() {
		out = append(out, d.Slug)
	}
	sort.Strings(out)
	return out
}
