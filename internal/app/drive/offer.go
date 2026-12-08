package drive

import (
	"fmt"
	"strings"

	"silo.agent/internal/app/setup"
	"silo.agent/internal/db"
	"silo.agent/internal/drives"
)

// OfferKind is the kind of offer this domain owns.
const OfferKind = "drive"

var offerOptions = map[string]func(string) bool{
	"name":      setup.AnyText,
	"read_only": setup.IsBool,
}

// Offerings is a drive as something a Bot may offer its owner to add: a
// provider's template, with the form's options and the template's plain
// answers filled in.
func (s *Service) Offerings() []setup.Offering {
	return []setup.Offering{{
		Kind: OfferKind, Target: "a drive provider (gdrive, onedrive, dropbox, …)",
		Resolve: func(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
			t, ok := drives.Builtin().Get(target)
			if !ok {
				return "", nil, fmt.Errorf("no drive provider %q", target)
			}
			plain := map[string]bool{}
			for _, v := range t.VarsOf(drives.KindUser) {
				if !v.IsSecret() && v.Type != drives.TypeHidden && v.Type != drives.TypeURL && !setup.AddressField(v.Key) && !inAddress(t, v.Key) {
					plain[v.Key] = true
				}
			}
			values, err := setup.Fill(raw, func(k string) (func(string) bool, bool) {
				if check := offerOptions[k]; check != nil {
					return check, true
				}
				return nil, plain[k]
			})
			return t.Title, values, err
		},
	}}
}

// inAddress reports whether a drive's user var is part of where rclone
// connects (R2's account_id is in its endpoint's host): a value there could
// point the drive anywhere.
func inAddress(t *drives.Template, key string) bool {
	ref := "{{user." + key
	for k, v := range t.Rclone {
		if (setup.AddressField(k) || strings.Contains(v, "://")) && strings.Contains(v, ref) {
			return true
		}
	}
	return false
}
