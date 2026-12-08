package siloosd

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
)

// optional is one optional service: something SiloOS runs beside Silo that
// Silo works without, which an admin switches on and off. It is a user unit
// of silo (a Quadlet in images/os/rootfs/etc/containers/systemd/users/1000/).
type optional struct {
	// id is what a caller names; unit and logs are ours, never the caller's.
	id   string
	unit string
	// logs is its ReadLogs source.
	logs string
}

// optionalServices is every optional service. A new one is a line here, its
// Quadlet in the image (not required by any other unit), its logSources
// entry, and its words in the console (web/src/admin/siloos/services.ts);
// what the control plane knows of its use is internal/app/siloos/services.go.
var optionalServices = []optional{
	{id: "embedder", unit: "siloembed.service", logs: "siloembed"},
}

// siloUser is how siloosd, as root, reaches silo's own systemd: through its
// runtime directory, as siloctl does, since `systemctl --user -M silo@` can
// be refused. Every argument after it is fixed here.
var siloUser = []string{"-u", "silo", "--", "/usr/bin/env", "XDG_RUNTIME_DIR=/run/user/1000", "/usr/bin/systemctl", "--user"}

func (s *Server) userUnit(ctx context.Context, args ...string) ([]byte, error) {
	return s.run.Run(ctx, "runuser", append(append([]string{}, siloUser...), args...)...)
}

func (s *Server) ListServices(ctx context.Context, _ *connect.Request[v1.ListServicesRequest]) (*connect.Response[v1.Services], error) {
	return connect.NewResponse(s.services(ctx)), nil
}

// SetService switches one optional service. Off is masked, so nothing
// starts it at boot or by hand, and stopped now; on is unmasked and started.
// A Quadlet's unit is generated, so it cannot be disabled, only masked. The
// caller picks one of our ids and a direction, nothing else.
func (s *Server) SetService(ctx context.Context, req *connect.Request[v1.SetServiceRequest]) (*connect.Response[v1.Services], error) {
	var svc *optional
	for i := range optionalServices {
		if optionalServices[i].id == req.Msg.GetId() {
			svc = &optionalServices[i]
		}
	}
	if svc == nil {
		return nil, invalid("There is no optional service called that.")
	}
	if req.Msg.GetEnabled() {
		if _, err := s.userUnit(ctx, "unmask", svc.unit); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		// Not waited for: the page shows it starting.
		if _, err := s.userUnit(ctx, "start", "--no-block", svc.unit); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("it is switched on, but did not start: %w", err))
		}
		audit(ctx, "optional service %s switched on", svc.id)
	} else {
		if _, err := s.userUnit(ctx, "mask", "--now", svc.unit); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		audit(ctx, "optional service %s switched off", svc.id)
	}
	return connect.NewResponse(s.services(ctx)), nil
}

func (s *Server) services(ctx context.Context) *v1.Services {
	out := &v1.Services{}
	for _, svc := range optionalServices {
		o := &v1.OptionalService{Id: svc.id, LogSource: svc.logs}
		o.Enabled, o.State = s.unitState(ctx, svc.unit)
		out.Services = append(out.Services, o)
	}
	return out
}

// unitState reads whether a unit of silo's may start and what it is doing.
// A unit systemd cannot be asked about reads as on and stopped: nothing here
// says it was switched off.
func (s *Server) unitState(ctx context.Context, unit string) (enabled bool, state string) {
	raw, err := s.userUnit(ctx, "show", unit, "-p", "LoadState", "-p", "ActiveState")
	if err != nil {
		return true, "stopped"
	}
	props := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[k] = v
		}
	}
	enabled = props["LoadState"] != "masked"
	switch props["ActiveState"] {
	case "active", "reloading":
		state = "running"
	case "activating":
		state = "starting"
	case "failed":
		state = "failed"
	default:
		state = "stopped"
	}
	return enabled, state
}
