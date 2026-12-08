package app

import (
	"errors"
	"regexp"

	"silo.agent/internal/app/setup"
	"silo.agent/internal/db"
)

// secretOfferKind is a secret as something a Bot may offer its owner to add.
const secretOfferKind = "secret"

var secretNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)

// registerOffers gives the setup domain every kind of thing a Bot may offer:
// each from the domain that owns it, in the order the tool lists them.
func (a *App) registerOffers() {
	for _, list := range [][]setup.Offering{a.Connectors.Offerings(), a.Channels.Offerings(), a.Drives.Offerings(), secretOfferings(), a.Knowledge.Offerings()} {
		for _, o := range list {
			a.Setup.Offer(o)
		}
	}
}

// secretOfferings is a secret by its name alone: the owner types the value
// in Silo's form, and it never passes through the Bot or the chat.
func secretOfferings() []setup.Offering {
	return []setup.Offering{{
		Kind: secretOfferKind, Target: "the secret's name (GITHUB_TOKEN)",
		Resolve: func(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
			if len(raw) > 0 {
				return "", nil, errors.New("a secret takes no options: target is its name, and the owner types the value")
			}
			if !secretNameRe.MatchString(target) {
				return "", nil, errors.New("a secret's name is letters, digits, _ . and -, starting with a letter or _")
			}
			return target, map[string]string{}, nil
		},
	}}
}
