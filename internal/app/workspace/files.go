package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"connectrpc.com/connect"
	"gorm.io/gorm"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/access"
	"silo.agent/internal/hub"
	"silo.agent/internal/ids"
	"silo.agent/internal/masker"
)

// Service reaches a Bot's workspace through its worker.
type Service struct {
	db   *gorm.DB
	hub  *hub.Hub
	mask func(botID string) *masker.Masker
	// onChange hears about every write or removal the human makes (the Files
	// tab, a restore from Changes), so the knowledge index can mark the folder
	// dirty.
	onChange func(botID, path string)
}

func New(gdb *gorm.DB, h *hub.Hub, mask func(botID string) *masker.Masker, onChange func(botID, path string)) *Service {
	return &Service{db: gdb, hub: h, mask: mask, onChange: onChange}
}

// Changed says the human changed path in the Bot's workspace.
func (s *Service) Changed(botID, path string) {
	if s.onChange != nil {
		s.onChange(botID, path)
	}
}

// PresentLimit is the byte budget asked of the worker when a file is shown or
// sent as an attachment. The Files tab previews far less (worker browseLimit).
const PresentLimit = 32 << 20

// Call runs one command on the Bot's worker and returns its result.
func (s *Service) Call(ctx context.Context, botID string, cmd *v1.Cmd) (string, error) {
	if !s.hub.Connected(botID) {
		return "", connect.NewError(connect.CodeFailedPrecondition, hub.ErrNoWorker)
	}
	if cmd.Id == "" {
		cmd.Id = ids.New()
	}
	out, err := s.hub.Exec(ctx, botID, cmd)
	if err != nil {
		if errors.Is(err, hub.ErrNoWorker) {
			return "", connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return "", err
	}
	return out, nil
}

func (s *Service) ListFiles(ctx context.Context, req *connect.Request[v1.ListFilesRequest]) (*connect.Response[v1.ListFilesResponse], error) {
	b, err := access.Bot(ctx, s.db, req.Msg.GetBotId(), access.Use)
	if err != nil {
		return nil, err
	}
	raw, err := s.Call(ctx, b.ID, &v1.Cmd{Body: &v1.Cmd_DirList{DirList: &v1.DirListCmd{Path: Rel(req.Msg.GetPath())}}})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		Dir      bool   `json:"dir"`
		Size     int64  `json:"size"`
		Modified string `json:"modified"`
	}
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, err
	}
	out := &v1.ListFilesResponse{}
	for _, r := range rows {
		out.Entries = append(out.Entries, &v1.FileEntry{
			Name: r.Name, Path: r.Path, Dir: r.Dir, Size: r.Size, Modified: r.Modified,
		})
	}
	return connect.NewResponse(out), nil
}

// readFileWait is how long a file preview waits on the worker.
const readFileWait = 30 * time.Second

func (s *Service) ReadFile(ctx context.Context, req *connect.Request[v1.ReadFileRequest]) (*connect.Response[v1.ReadFileResponse], error) {
	b, err := access.Bot(ctx, s.db, req.Msg.GetBotId(), access.Use)
	if err != nil {
		return nil, err
	}
	path := Rel(req.Msg.GetPath())
	if path == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("path required"))
	}
	// A preview never waits on the machine for long: a worker that went
	// quiet would otherwise hold the request (and a browser's connection to
	// the CP) open for good, while the thread waits on the same host.
	rctx, cancel := context.WithTimeout(ctx, readFileWait)
	defer cancel()
	f, err := s.Read(rctx, b.ID, path, 0)
	if err != nil {
		if rctx.Err() != nil && ctx.Err() == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the machine did not answer in time"))
		}
		return nil, err
	}
	content, data := "", f.Data
	if !f.Binary {
		content = s.mask(b.ID).Apply(string(f.Data))
		data = []byte(content)
	}
	return connect.NewResponse(&v1.ReadFileResponse{
		Name:      f.Name,
		Content:   content,
		Binary:    f.Binary,
		Truncated: f.Truncated,
		Size:      f.Size,
		Data:      data,
	}), nil
}

func (s *Service) Mkdir(ctx context.Context, req *connect.Request[v1.MkdirRequest]) (*connect.Response[v1.FileOpResponse], error) {
	b, err := access.Bot(ctx, s.db, req.Msg.GetBotId(), access.Use)
	if err != nil {
		return nil, err
	}
	path := Rel(req.Msg.GetPath())
	if path == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("path required"))
	}
	if _, err := s.Call(ctx, b.ID, &v1.Cmd{Body: &v1.Cmd_Mkdir{Mkdir: &v1.MkdirCmd{Path: path}}}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.FileOpResponse{}), nil
}

func (s *Service) RemoveFile(ctx context.Context, req *connect.Request[v1.RemoveFileRequest]) (*connect.Response[v1.FileOpResponse], error) {
	b, err := access.Bot(ctx, s.db, req.Msg.GetBotId(), access.Use)
	if err != nil {
		return nil, err
	}
	path := Rel(req.Msg.GetPath())
	if path == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("path required"))
	}
	if _, err := s.Call(ctx, b.ID, &v1.Cmd{Body: &v1.Cmd_Remove{Remove: &v1.RemoveCmd{Path: path}}}); err != nil {
		return nil, err
	}
	s.Changed(b.ID, path)
	return connect.NewResponse(&v1.FileOpResponse{}), nil
}

// PutMax matches the worker's putLimit. Previews stay smaller (worker browseLimit).
const PutMax = 50 << 20

func (s *Service) PutFile(ctx context.Context, req *connect.Request[v1.PutFileRequest]) (*connect.Response[v1.FileOpResponse], error) {
	b, err := access.Bot(ctx, s.db, req.Msg.GetBotId(), access.Use)
	if err != nil {
		return nil, err
	}
	path := Rel(req.Msg.GetPath())
	if path == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("path required"))
	}
	data := req.Msg.GetData()
	if len(data) > PutMax {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("file too large (max 50 MB)"))
	}
	if err := s.Put(ctx, b.ID, path, data); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.FileOpResponse{}), nil
}

// Put writes one workspace file through the worker.
func (s *Service) Put(ctx context.Context, botID, path string, data []byte) error {
	if _, err := s.Call(ctx, botID, &v1.Cmd{Body: &v1.Cmd_PutFile{PutFile: &v1.PutFileCmd{Path: path, Data: data}}}); err != nil {
		return err
	}
	s.Changed(botID, path)
	return nil
}
