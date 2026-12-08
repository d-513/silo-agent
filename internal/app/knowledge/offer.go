package knowledge

import (
	"errors"

	"silo.agent/internal/app/setup"
	"silo.agent/internal/db"
)

// OfferKind is the kind of offer this domain owns.
const OfferKind = "knowledge_folder"

// Offerings is a workspace folder as something a Bot may offer its owner to
// index: the folder's path, checked as adding it checks it. Nothing else is
// filled in; whether the folder is there is found when the owner adds it.
func (s *Service) Offerings() []setup.Offering {
	return []setup.Offering{{
		Kind: OfferKind, Target: "a folder of the workspace to make searchable (reports/2026)",
		Resolve: func(_ *db.Bot, target string, raw map[string]any) (string, map[string]string, error) {
			if !s.cfg().Knowledge.Enabled {
				return "", nil, errors.New("Knowledge is turned off on this server")
			}
			if len(raw) > 0 {
				return "", nil, errors.New("a folder takes no options: target is its path")
			}
			p, err := knowledgePath(target)
			if err != nil {
				return "", nil, err
			}
			return p, map[string]string{}, nil
		},
	}}
}
