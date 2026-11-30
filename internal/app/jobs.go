package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"gorm.io/gorm"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/access"
	"silo.agent/internal/app/tool"
	"silo.agent/internal/db"
	"silo.agent/internal/ids"
	"silo.agent/internal/security"
	"silo.agent/internal/textx"
)

// Background jobs (see db.Job): a bash command the Bot starts and does not
// wait for. The worker runs it in its own session with its output in a log
// (cmd/silo-worker/jobs.go) and reports how it is doing; here each one is a
// row of the conversation that started it. When one ends, that conversation
// hears it like a finished subagent: a live run is nudged (its sleep
// returns), an idle one is woken with a report, unless the Bot already saw
// the end (it watched or stopped the job itself).

const (
	jobsKind = "jobs" // the bus ping that tells viewers to refetch
	// jobResultMax is how much of a job's last output its report carries.
	jobResultMax = 4000
	// jobsShown is how many ended jobs a chat lists after its running ones.
	jobsShown = 10
)

// jobDefs are the background job tools: the terminal's background switch is
// on the terminal itself; these are the silo_runtime side.
func (a *App) jobDefs() []tool.Def {
	return []tool.Def{
		{
			Name:        "job_start",
			Description: "Start a bash command as a background job on this machine and return at once with its id, its log path and its first two seconds of output. No time limit; you are told when it ends.",
			Params: tool.Object(map[string]any{
				"command": map[string]any{"type": "string"},
				"name":    map[string]any{"type": "string", "description": "a few words for the human"},
			}, "command"),
			Connector: security.Jobs, Action: "start",
			ExposePython: true, Writes: true,
			Run: text(func(ctx context.Context, c *tool.Call) (string, error) {
				return a.startJob(ctx, c, c.Str("command"), c.Str("name"))
			}),
		},
		{
			Name:        "jobs",
			Description: "This conversation's background jobs, running first.",
			Params:      tool.Object(map[string]any{}),
			Connector:   security.Jobs, Action: "list",
			ExposePython: true,
			Run: text(func(_ context.Context, c *tool.Call) (string, error) {
				return a.listJobsTool(c)
			}),
		},
		{
			Name:        "job_watch",
			Description: "A background job's state and the output it printed since you last watched it (a digest when long).",
			Params: tool.Object(map[string]any{
				"id": map[string]any{"type": "string", "description": "the job's id, an id prefix or its name"},
			}, "id"),
			Connector: security.Jobs, Action: "watch",
			ExposePython: true,
			Run: text(func(ctx context.Context, c *tool.Call) (string, error) {
				return a.watchJobTool(ctx, c)
			}),
		},
		{
			Name:        "job_stop",
			Description: "Stop a background job and everything it started.",
			Params: tool.Object(map[string]any{
				"id": map[string]any{"type": "string", "description": "the job's id, an id prefix or its name"},
			}, "id"),
			Connector: security.Jobs, Action: "stop",
			ExposePython: true,
			Run: text(func(ctx context.Context, c *tool.Call) (string, error) {
				return a.stopJobTool(ctx, c)
			}),
		},
	}
}

// startJob starts a job for the calling conversation. The row is made first,
// so the worker's first report finds it.
func (a *App) startJob(ctx context.Context, c *tool.Call, command, name string) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", errors.New("command is empty")
	}
	if !a.Hub.WaitConnected(ctx, c.Bot.ID, 90*time.Second) {
		return "", errors.New("the Bot machine is not running yet")
	}
	if c.Def.Writes {
		a.Changes.Begin(ctx, c.Bot.ID, c.RunID)
	}
	name = oneLine(strings.TrimSpace(name), 60)
	if name == "" {
		name = oneLine(command, 60)
	}
	job := db.Job{
		ID: ids.New(), BotID: c.Bot.ID, ChatID: c.ChatID, RunID: c.RunID, Name: name,
		Command: textx.ValidUTF8(a.Mask(c.Bot.ID).Apply(command)), State: "running", StartedAt: time.Now(),
	}
	job.Log = "bot/jobs/" + job.ID + ".log"
	if err := a.DB.Create(&job).Error; err != nil {
		return "", err
	}
	cmd := &v1.Cmd{Id: ids.New(), RunId: c.RunID, Body: &v1.Cmd_JobStart{JobStart: &v1.JobStartCmd{
		JobId: job.ID, Name: name, Command: command, Session: a.pySession(c.RunID),
	}}}
	out, err := a.Hub.ExecResult(ctx, c.Bot.ID, cmd)
	if err != nil {
		a.DB.Delete(&db.Job{}, "id = ?", job.ID)
		return "", err
	}
	var ans struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Log      string `json:"log"`
		State    string `json:"state"`
		ExitCode *int   `json:"exit_code"`
		Output   string `json:"output"`
	}
	if err := json.Unmarshal([]byte(out.Out), &ans); err != nil {
		return "", fmt.Errorf("the machine answered: %s", out.Out)
	}
	if ans.State != "" && ans.State != "running" {
		// It ended before the answer: the Bot reads its end here, so the end
		// is not reported again.
		a.DB.Model(&db.Job{}).Where("id = ?", job.ID).Update("reported", true)
	}
	a.pingLead(c.Bot.ID, c.ChatID, jobsKind)
	if c.Structured() {
		b, _ := json.Marshal(ans)
		return string(b), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Started background job %q (id %s). Full output: %s.\n", name, job.ID, job.Log)
	if ans.State != "" && ans.State != "running" {
		code := 0
		if ans.ExitCode != nil {
			code = *ans.ExitCode
		}
		fmt.Fprintf(&b, "It already ended (%s, exit %d).\n", ans.State, code)
	} else {
		b.WriteString("It keeps running after this turn; you will be told when it ends. End your turn or sleep rather than polling; silo_runtime.job_watch(\"" + job.ID[:8] + "\") shows its progress and new output.\n")
	}
	if strings.TrimSpace(ans.Output) != "" {
		b.WriteString("First output:\n" + ans.Output)
	} else {
		b.WriteString("No output yet.")
	}
	return b.String(), nil
}

// findJob resolves what the Bot calls a job: an id, an id prefix of six or
// more characters, or a name, among the conversation's jobs (the Bot's, for
// a call that belongs to no conversation).
func (a *App) findJob(botID, chatID, ref string) (*db.Job, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, errors.New("name the job: its id or its name")
	}
	q := a.DB.Where("bot_id = ?", botID)
	if chatID != "" {
		q = q.Where("chat_id = ?", chatID)
	}
	var rows []db.Job
	q.Order("started_at DESC").Limit(200).Find(&rows)
	var hits []*db.Job
	for i := range rows {
		j := &rows[i]
		if j.ID == ref {
			return j, nil
		}
		if (len(ref) >= 6 && strings.HasPrefix(j.ID, ref)) || strings.EqualFold(j.Name, ref) {
			hits = append(hits, j)
		}
	}
	switch len(hits) {
	case 0:
		return nil, fmt.Errorf("no job %q in this conversation; jobs() lists them", ref)
	case 1:
		return hits[0], nil
	}
	// The newest of several with one name is the one meant.
	if strings.EqualFold(hits[0].Name, ref) {
		return hits[0], nil
	}
	return nil, fmt.Errorf("%q matches %d jobs; use the id", ref, len(hits))
}

func (a *App) chatJobs(botID, chatID string) []db.Job {
	var running, ended []db.Job
	q := a.DB.Where("bot_id = ?", botID)
	if chatID != "" {
		q = q.Where("chat_id = ?", chatID)
	}
	q.Session(&gorm.Session{}).Where("state = ?", "running").Order("started_at").Find(&running)
	q.Session(&gorm.Session{}).Where("state <> ?", "running").Order("ended_at DESC").Limit(jobsShown).Find(&ended)
	return append(running, ended...)
}

// jobView is a job as the Bot reads it.
func jobView(j *db.Job) map[string]any {
	m := map[string]any{"id": j.ID, "name": j.Name, "state": j.State, "log": j.Log, "command": j.Command}
	if j.State == "running" {
		m["running_for"] = time.Since(j.StartedAt).Round(time.Second).String()
	} else {
		m["exit_code"] = j.ExitCode
		if j.EndedAt != nil {
			m["ran_for"] = j.EndedAt.Sub(j.StartedAt).Round(time.Second).String()
		}
	}
	if j.HasProgress {
		m["progress"] = map[string]any{"done": j.ProgressDone, "total": j.ProgressTotal, "label": j.ProgressLabel}
	}
	if j.LastLine != "" {
		m["last_line"] = j.LastLine
	}
	return m
}

func (a *App) listJobsTool(c *tool.Call) (string, error) {
	rows := a.chatJobs(c.Bot.ID, c.ChatID)
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		out = append(out, jobView(&rows[i]))
	}
	b, _ := json.Marshal(map[string]any{"jobs": out})
	return string(b), nil
}

func (a *App) watchJobTool(ctx context.Context, c *tool.Call) (string, error) {
	j, err := a.findJob(c.Bot.ID, c.ChatID, c.Str("id"))
	if err != nil {
		return "", err
	}
	ans := jobView(j)
	if a.Hub.Connected(c.Bot.ID) {
		cmd := &v1.Cmd{Id: ids.New(), RunId: c.RunID, Body: &v1.Cmd_JobWatch{JobWatch: &v1.JobWatchCmd{JobId: j.ID, Mode: "new"}}}
		if out, err := a.Hub.ExecResult(ctx, c.Bot.ID, cmd); err == nil {
			var w map[string]any
			if json.Unmarshal([]byte(out.Out), &w) == nil {
				for k, v := range w {
					ans[k] = v
				}
			}
		} else if j.State == "running" {
			ans["note"] = "The machine does not know this job any more: " + err.Error()
		}
	}
	if j.State != "running" {
		if _, ok := ans["output"]; !ok && j.Result != "" {
			ans["output"] = j.Result
		}
		// The Bot has read how it ended: nothing to report.
		a.DB.Model(&db.Job{}).Where("id = ?", j.ID).Update("reported", true)
	}
	b, _ := json.Marshal(ans)
	return string(b), nil
}

func (a *App) stopJobTool(ctx context.Context, c *tool.Call) (string, error) {
	j, err := a.findJob(c.Bot.ID, c.ChatID, c.Str("id"))
	if err != nil {
		return "", err
	}
	// The Bot stopped it, so its end is no news.
	a.DB.Model(&db.Job{}).Where("id = ?", j.ID).Update("reported", true)
	if j.State == "running" {
		if err := a.sendJobStop(ctx, j); err != nil {
			return "", err
		}
	}
	b, _ := json.Marshal(map[string]any{"id": j.ID, "name": j.Name, "state": "stopped"})
	return string(b), nil
}

func (a *App) sendJobStop(ctx context.Context, j *db.Job) error {
	if !a.Hub.Connected(j.BotID) {
		a.jobsLost(j.BotID, "the machine is not running", j.ID)
		return nil
	}
	cmd := &v1.Cmd{Id: ids.New(), Body: &v1.Cmd_JobStop{JobStop: &v1.JobStopCmd{JobId: j.ID}}}
	_, err := a.Hub.ExecResult(ctx, j.BotID, cmd)
	return err
}

// --- what the machine reports ---

// jobUpdated files a job's report. The first report of its end (the row
// still running) takes the rest of its output for the report and tells the
// conversation.
func (a *App) jobUpdated(botID string, u *v1.JobUpdate) {
	if a.DB == nil || u.GetJobId() == "" {
		return
	}
	fields := map[string]any{"last_line": textx.ValidUTF8(oneLine(u.GetLastLine(), 300))}
	if p := u.GetProgress(); p != nil {
		fields["progress_done"], fields["progress_total"] = p.GetDone(), p.GetTotal()
		fields["progress_label"], fields["has_progress"] = textx.ValidUTF8(oneLine(p.GetLabel(), 120)), true
	}
	if ms := u.GetLastOutputMs(); ms > 0 {
		t := time.UnixMilli(ms)
		fields["last_output_at"] = &t
	}
	if u.GetState() == "running" {
		a.DB.Model(&db.Job{}).Where("id = ? AND bot_id = ? AND state = ?", u.GetJobId(), botID, "running").Updates(fields)
		a.pingJob(botID, u.GetJobId())
		return
	}
	fields["state"], fields["exit_code"] = u.GetState(), int(u.GetExitCode())
	ended := time.Now()
	if ms := u.GetEndedMs(); ms > 0 {
		ended = time.UnixMilli(ms)
	}
	fields["ended_at"] = &ended
	res := a.DB.Model(&db.Job{}).Where("id = ? AND bot_id = ? AND state = ?", u.GetJobId(), botID, "running").Updates(fields)
	if res.RowsAffected == 0 {
		return // known already, or not ours
	}
	go a.jobEnded(botID, u.GetJobId())
}

// jobsSeen settles the machine's list of its jobs: each is filed, and a job
// still running here that the machine does not know was lost with it.
func (a *App) jobsSeen(botID string, snap *v1.JobSnapshot) {
	if a.DB == nil {
		return
	}
	known := make([]string, 0, len(snap.GetJobs()))
	for _, u := range snap.GetJobs() {
		a.jobUpdated(botID, u)
		known = append(known, u.GetJobId())
	}
	var lost []string
	q := a.DB.Model(&db.Job{}).Where("bot_id = ? AND state = ?", botID, "running")
	if len(known) > 0 {
		q = q.Where("id NOT IN ?", known)
	}
	q.Pluck("id", &lost)
	if len(lost) > 0 {
		a.jobsLost(botID, "the machine restarted", lost...)
	}
}

// jobsLost ends running jobs the machine went away under (all of a Bot's
// with no ids).
func (a *App) jobsLost(botID, why string, jobIDs ...string) {
	if a.DB == nil {
		return
	}
	q := a.DB.Model(&db.Job{}).Where("bot_id = ? AND state = ?", botID, "running")
	if len(jobIDs) > 0 {
		q = q.Where("id IN ?", jobIDs)
	}
	var rows []db.Job
	q.Find(&rows)
	now := time.Now()
	for _, j := range rows {
		if a.DB.Model(&db.Job{}).Where("id = ? AND state = ?", j.ID, "running").Updates(map[string]any{
			"state": "lost", "ended_at": &now, "exit_code": -1,
			"result": "The job was lost: " + why + " while it ran. Its log (" + j.Log + ") has what it printed until then.",
		}).RowsAffected > 0 {
			a.tellJobEnded(&j)
		}
	}
}

// jobEnded reads what the job printed since the Bot last looked, keeps it for
// the report, and tells the conversation.
func (a *App) jobEnded(botID, jobID string) {
	var j db.Job
	a.DB.Where("id = ?", jobID).Limit(1).Find(&j)
	if j.ID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := &v1.Cmd{Id: ids.New(), Body: &v1.Cmd_JobWatch{JobWatch: &v1.JobWatchCmd{JobId: j.ID, Mode: "new"}}}
	if out, err := a.Hub.ExecResult(ctx, botID, cmd); err == nil {
		var w struct {
			Output string `json:"output"`
			Note   string `json:"note"`
		}
		if json.Unmarshal([]byte(out.Out), &w) == nil {
			res := w.Output
			if strings.TrimSpace(res) == "" {
				res = w.Note
			}
			j.Result = textx.TruncateUTF8(a.Mask(botID).Apply(res), jobResultMax)
			a.DB.Model(&db.Job{}).Where("id = ?", j.ID).Update("result", j.Result)
		}
	}
	a.tellJobEnded(&j)
}

// tellJobEnded nudges the conversation's live run and wakes it once idle,
// unless the Bot already knows.
func (a *App) tellJobEnded(j *db.Job) {
	a.pingLead(j.BotID, j.ChatID, jobsKind)
	var now db.Job
	a.DB.Select("reported, state, exit_code").Where("id = ?", j.ID).Limit(1).Find(&now)
	if now.Reported || j.ChatID == "" {
		return
	}
	if lr := a.liveRunFor(j.BotID, j.ChatID); lr != nil {
		lr.signal(fmt.Sprintf("background job %q ended (%s)", j.Name, jobOutcome(now.State, now.ExitCode)))
	}
	a.scheduleWake(j.BotID, j.ChatID)
}

func jobOutcome(state string, code int) string {
	if state == "exited" {
		return fmt.Sprintf("exit %d", code)
	}
	return state
}

// pingJob tells the viewers of a job's conversation that it moved.
func (a *App) pingJob(botID, jobID string) {
	var j db.Job
	a.DB.Select("chat_id").Where("id = ?", jobID).Limit(1).Find(&j)
	a.pingLead(botID, j.ChatID, jobsKind)
}

// --- reports and notes ---

// unreadJobs are a conversation's jobs that ended without the Bot hearing.
func (a *App) unreadJobs(chatID string) []db.Job {
	var rows []db.Job
	a.DB.Where("chat_id = ? AND reported = ? AND state <> ?", chatID, false, "running").Order("ended_at").Find(&rows)
	return rows
}

// jobReportSection is one ended job in a wake's report.
func jobReportSection(j *db.Job) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### Job %s — %s\n", j.Name, jobOutcome(j.State, j.ExitCode))
	fmt.Fprintf(&b, "Command: %s\nLog: %s\n", oneLine(j.Command, 300), j.Log)
	res := strings.TrimSpace(j.Result)
	if res == "" {
		res = "(no new output)"
	}
	b.WriteString("Output since you last looked:\n" + res + "\n")
	return b.String()
}

// jobsState is the jobs part of a conversation's status note: only what
// changes when something happened to a job (no durations, no progress).
func (a *App) jobsState(chatID string) string {
	var rows []db.Job
	a.DB.Where("chat_id = ? AND (state = ? OR reported = ?)", chatID, "running", false).Order("started_at").Find(&rows)
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<jobs>\n")
	for _, j := range rows {
		if j.State == "running" {
			fmt.Fprintf(&b, "- %s (%s): running\n", j.Name, j.ID[:8])
			continue
		}
		fmt.Fprintf(&b, "- %s (%s): %s — result unread (job_watch)\n", j.Name, j.ID[:8], jobOutcome(j.State, j.ExitCode))
	}
	b.WriteString("</jobs>")
	return b.String()
}

// jobActivity is a Bot's running jobs as rows of its activity.
func (a *App) jobActivity(botID, userID string, manager bool) []*v1.BotActivity {
	var rows []db.Job
	a.DB.Where("bot_id = ? AND state = ?", botID, "running").Order("started_at").Find(&rows)
	if len(rows) == 0 {
		return nil
	}
	var out []*v1.BotActivity
	for _, j := range rows {
		var c db.Chat
		a.DB.Where("id = ?", j.ChatID).Limit(1).Find(&c)
		owner := &c
		if c.SubagentID != "" {
			var sa db.Subagent
			a.DB.Select("parent_chat_id").Where("id = ?", c.SubagentID).Limit(1).Find(&sa)
			owner = a.leadOf(sa.ParentChatID)
		}
		if c.ID == "" || owner == nil || !access.CanRead(owner, userID, manager) {
			out = append(out, &v1.BotActivity{Kind: kindHidden, State: stateWorking})
			continue
		}
		row := &v1.BotActivity{ChatId: c.ID, Kind: "job", Title: j.Name, Step: "terminal", State: stateWorking}
		if j.HasProgress && j.ProgressTotal > 0 {
			// The count reads as the progress beside its name.
			row.Task = j.ProgressLabel
			if row.Task == "" {
				row.Task = j.Name
			}
			row.TaskDone, row.TaskTotal = int32(j.ProgressDone), int32(j.ProgressTotal)
		}
		out = append(out, row)
	}
	return out
}

// dropJobs stops and forgets a conversation's jobs (the chat is deleted).
func (a *App) dropJobs(botID, chatID string) {
	var rows []db.Job
	a.DB.Where("chat_id = ? AND state = ?", chatID, "running").Find(&rows)
	for i := range rows {
		a.DB.Model(&db.Job{}).Where("id = ?", rows[i].ID).Update("reported", true)
		j := rows[i]
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = a.sendJobStop(ctx, &j)
		}()
	}
	a.DB.Where("chat_id = ?", chatID).Delete(&db.Job{})
}

// --- the UI ---

func (a *App) protoJob(j *db.Job) *v1.Job {
	out := &v1.Job{
		Id: j.ID, BotId: j.BotID, ChatId: j.ChatID, Name: j.Name, Command: j.Command, State: j.State,
		ExitCode: int32(j.ExitCode), ProgressDone: j.ProgressDone, ProgressTotal: j.ProgressTotal,
		ProgressLabel: j.ProgressLabel, HasProgress: j.HasProgress, LastLine: j.LastLine, Log: j.Log,
		StartedAt: j.StartedAt.Format(time.RFC3339),
	}
	if j.EndedAt != nil {
		out.EndedAt = j.EndedAt.Format(time.RFC3339)
	}
	if j.LastOutputAt != nil {
		out.LastOutputAt = j.LastOutputAt.Format(time.RFC3339)
	}
	return out
}

func (a *App) ListJobs(ctx context.Context, req *connect.Request[v1.ListJobsRequest]) (*connect.Response[v1.ListJobsResponse], error) {
	if _, err := a.chat(ctx, req.Msg.GetBotId(), req.Msg.GetChatId(), access.Read); err != nil {
		return nil, err
	}
	out := &v1.ListJobsResponse{}
	rows := a.chatJobs(req.Msg.GetBotId(), req.Msg.GetChatId())
	for i := range rows {
		out.Jobs = append(out.Jobs, a.protoJob(&rows[i]))
	}
	return connect.NewResponse(out), nil
}

// job is one job the caller may see: in a conversation they read.
func (a *App) job(ctx context.Context, botID, id string, need access.ChatNeed) (*db.Job, error) {
	j, err := access.Row[db.Job](ctx, a.DB, botID, id, "job", access.Use)
	if err != nil {
		return nil, err
	}
	if j.ChatID != "" {
		if _, err := a.chat(ctx, botID, j.ChatID, need); err != nil {
			return nil, err
		}
	}
	return j, nil
}

// StopJob is a person stopping a job: the conversation hears that it ended.
func (a *App) StopJob(ctx context.Context, req *connect.Request[v1.StopJobRequest]) (*connect.Response[v1.StopJobResponse], error) {
	j, err := a.job(ctx, req.Msg.GetBotId(), req.Msg.GetId(), access.Read)
	if err != nil {
		return nil, err
	}
	if j.State == "running" {
		if err := a.sendJobStop(ctx, j); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	return connect.NewResponse(&v1.StopJobResponse{}), nil
}

// GetJobLog is the end of a job's log, read from the machine while it is up.
func (a *App) GetJobLog(ctx context.Context, req *connect.Request[v1.GetJobLogRequest]) (*connect.Response[v1.GetJobLogResponse], error) {
	j, err := a.job(ctx, req.Msg.GetBotId(), req.Msg.GetId(), access.Read)
	if err != nil {
		return nil, err
	}
	if !a.Hub.Connected(j.BotID) {
		return connect.NewResponse(&v1.GetJobLogResponse{Text: j.Result}), nil
	}
	cmd := &v1.Cmd{Id: ids.New(), Body: &v1.Cmd_JobWatch{JobWatch: &v1.JobWatchCmd{JobId: j.ID, Mode: "tail"}}}
	out, err := a.Hub.ExecResult(ctx, j.BotID, cmd)
	if err != nil {
		// A job a restart lost is not on the machine: what was kept of it.
		return connect.NewResponse(&v1.GetJobLogResponse{Text: j.Result}), nil
	}
	var ans struct {
		Text      string `json:"text"`
		Truncated bool   `json:"truncated"`
	}
	_ = json.Unmarshal([]byte(out.Out), &ans)
	return connect.NewResponse(&v1.GetJobLogResponse{Text: ans.Text, Truncated: ans.Truncated}), nil
}
