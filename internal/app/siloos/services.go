package siloos

import (
	"context"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/gen/silo/v1/silov1connect"
	"silo.agent/internal/config"
	"silo.agent/internal/llm"
)

// inUse says, per optional service of siloosd's list (by its id there),
// whether Silo is set to use it now, so the page can warn before it is
// switched off. siloosd knows the machine and nothing of Silo's settings;
// this is the half only the control plane knows. A service with no entry is
// never in use.
var inUse = map[string]func(config.Config) bool{
	// The embedder: the embedding model is the Silo Embedder's.
	"embedder": func(c config.Config) bool {
		p, _, ok := llm.Split(c.EmbedModel)
		return ok && p == llm.SiloEmbed
	},
}

func (s *Service) mark(res *connect.Response[v1.Services], err error) (*connect.Response[v1.Services], error) {
	if err != nil {
		return nil, err
	}
	cfg := s.cfg()
	for _, svc := range res.Msg.GetServices() {
		if used := inUse[svc.GetId()]; used != nil {
			svc.InUse = used(cfg)
		}
	}
	return res, nil
}

func (s *Service) ListSiloOSServices(ctx context.Context, req *connect.Request[v1.ListServicesRequest]) (*connect.Response[v1.Services], error) {
	return s.mark(call(ctx, s, req, silov1connect.SiloOSDClient.ListServices))
}

func (s *Service) SetSiloOSService(ctx context.Context, req *connect.Request[v1.SetServiceRequest]) (*connect.Response[v1.Services], error) {
	return s.mark(call(ctx, s, req, silov1connect.SiloOSDClient.SetService))
}
