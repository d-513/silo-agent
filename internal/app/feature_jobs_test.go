package app_test

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/apptest"
	"silo.agent/internal/db"
	"silo.agent/internal/llm/dummy"
)

func waitJob(t *testing.T, h *apptest.H, chatID string, done func(db.Job) bool) db.Job {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var j db.Job
		h.DB.Where("chat_id = ?", chatID).Order("started_at DESC").Limit(1).Find(&j)
		if j.ID != "" && done(j) {
			return j
		}
		time.Sleep(100 * time.Millisecond)
	}
	var rows []db.Job
	h.DB.Where("chat_id = ?", chatID).Find(&rows)
	t.Fatalf("job never got there: %+v", rows)
	return db.Job{}
}

// A terminal command with background: true returns at once; when the job
// ends, the idle conversation is woken with how it ended and what it printed.
func TestBackgroundJobWakesTheChat(t *testing.T) {
	dummy.Reset()
	dummy.Script("Test_JOB1",
		memCall("terminal", `{"command":"echo started; for i in 1 2; do echo \"::silo-progress $i/2 steps\"; sleep 1.5; done; echo done-line; exit 2","background":true,"name":"slow build"}`),
		dummy.Turn{Text: "started it"},
	)
	h := subagentHarness(t)
	bot := h.CreateBot("Jobs")
	id := bot.GetId()
	h.StartWorker(id)
	chat := h.FirstChat(id)

	run, _ := h.Send(id, chat, "Test_JOB1 go")
	evs := h.WaitRun(run)
	res := toolResult(evs, "terminal")
	if !strings.Contains(res, `Started background job "slow build"`) || !strings.Contains(res, "bot/jobs/") || !strings.Contains(res, "started") {
		t.Fatalf("start result: %q", res)
	}
	if strings.Contains(res, "silo-progress") {
		t.Fatalf("marker reached the model: %q", res)
	}

	j := waitJob(t, h, chat, func(j db.Job) bool { return j.State == "exited" })
	if j.ExitCode != 2 || !j.HasProgress || j.ProgressDone != 2 || j.ProgressTotal != 2 || j.ProgressLabel != "steps" {
		t.Fatalf("job row: %+v", j)
	}

	wakes := waitReportRuns(t, h, chat, 1)
	wevs := h.WaitRun(wakes[0].ID)
	rep, _ := find(wevs, "subagent_report")
	if rep.Tool != "%slow build:exit 2" || !strings.Contains(rep.Body, "done-line") || !strings.Contains(rep.Body, "### Job slow build — exit 2") {
		t.Fatalf("report %+v", rep)
	}
	if !strings.Contains(lastChatRequest(t, h, id), "background jobs you started ended") {
		t.Fatal("the wake did not read as a job report")
	}
	settle()
	if n := len(reportRuns(h, chat)); n != 1 {
		t.Fatalf("%d wakes", n)
	}

	jobs, err := h.Client.ListJobs(h.Ctx(), connect.NewRequest(&v1.ListJobsRequest{BotId: id, ChatId: chat}))
	if err != nil || len(jobs.Msg.GetJobs()) != 1 || jobs.Msg.GetJobs()[0].GetState() != "exited" {
		t.Fatalf("ListJobs: %v %v", err, jobs)
	}
	log, err := h.Client.GetJobLog(h.Ctx(), connect.NewRequest(&v1.GetJobLogRequest{BotId: id, Id: j.ID}))
	if err != nil || !strings.Contains(log.Msg.GetText(), "done-line") || strings.Contains(log.Msg.GetText(), "silo-progress") {
		t.Fatalf("GetJobLog: %v %q", err, log.Msg.GetText())
	}
}

// A job that ends inside the start's first moments is read there, and one
// the Bot stops itself is no news: neither wakes the conversation.
func TestJobTheBotAlreadyKnowsDoesNotWake(t *testing.T) {
	dummy.Reset()
	dummy.Script("Test_JOB2",
		memCall("terminal", `{"command":"echo quick","background":true}`),
		memCall("terminal", `{"command":"sleep 30","background":true,"name":"sleeper"}`),
		memCall("job_stop", `{"id":"sleeper"}`),
		dummy.Turn{Text: "ok"},
	)
	h := apptest.New(t, apptest.WithChatTools())
	bot := h.CreateBot("Jobs")
	id := bot.GetId()
	h.StartWorker(id)
	chat := h.FirstChat(id)
	run, _ := h.Send(id, chat, "Test_JOB2 go")
	evs := h.WaitRun(run)
	if res := toolResult(evs, "terminal"); !strings.Contains(res, "It already ended (exited, exit 0)") {
		t.Fatalf("quick job: %q", res)
	}
	if res := toolResult(evs, "job_stop"); !strings.Contains(res, `"state":"stopped"`) {
		t.Fatalf("stop: %q", res)
	}
	waitJob(t, h, chat, func(j db.Job) bool { return j.Name == "sleeper" && j.State == "stopped" })
	settle()
	settle()
	if n := len(reportRuns(h, chat)); n != 0 {
		t.Fatalf("%d wakes for jobs the Bot knew about", n)
	}
}

// A person stopping a job is news to the Bot: the conversation hears it.
func TestStopJobByAPersonWakes(t *testing.T) {
	dummy.Reset()
	dummy.Script("Test_JOB3",
		memCall("terminal", `{"command":"echo serving; sleep 60","background":true,"name":"server"}`),
		dummy.Turn{Text: "running"},
	)
	h := apptest.New(t)
	bot := h.CreateBot("Jobs")
	id := bot.GetId()
	h.StartWorker(id)
	chat := h.FirstChat(id)
	run, _ := h.Send(id, chat, "Test_JOB3 go")
	h.WaitRun(run)
	j := waitJob(t, h, chat, func(j db.Job) bool { return j.State == "running" })

	got, err := h.Client.GetBot(h.Ctx(), connect.NewRequest(&v1.GetBotRequest{Id: id}))
	if err != nil {
		t.Fatal(err)
	}
	var row *v1.BotActivity
	for _, a := range got.Msg.GetActivity() {
		if a.GetKind() == "job" {
			row = a
		}
	}
	if row == nil || row.GetTitle() != "server" || row.GetChatId() != chat {
		t.Fatalf("activity: %v", got.Msg.GetActivity())
	}

	if _, err := h.Client.StopJob(h.Ctx(), connect.NewRequest(&v1.StopJobRequest{BotId: id, Id: j.ID})); err != nil {
		t.Fatal(err)
	}
	waitJob(t, h, chat, func(j db.Job) bool { return j.State == "stopped" })
	wakes := waitReportRuns(t, h, chat, 1)
	rep, _ := find(h.WaitRun(wakes[0].ID), "subagent_report")
	if rep.Tool != "%server:stopped" || !strings.Contains(rep.Body, "serving") {
		t.Fatalf("report %+v", rep)
	}
}

// The terminal is bash and keeps the conversation's directory; a command's
// progress lines become progress events and leave its output.
func TestTerminalIsBashKeepsTheDirectoryAndReportsProgress(t *testing.T) {
	dummy.Reset()
	dummy.Script("Test_JOB4",
		memCall("terminal", `{"command":"mkdir -p deep/er && cd deep/er && [[ -d . ]] && echo moved"}`),
		memCall("terminal", `{"command":"for i in 1 2 3; do echo \"::silo-progress $i/3 rows\"; sleep 0.3; done; pwd"}`),
		dummy.Turn{Text: "done"},
	)
	h := apptest.New(t)
	bot := h.CreateBot("Shell")
	id := bot.GetId()
	h.StartWorker(id)
	chat := h.FirstChat(id)
	run, _ := h.Send(id, chat, "Test_JOB4 go")
	evs := h.WaitRun(run)
	var results []string
	var progress int
	for _, ev := range evs {
		switch ev.Kind {
		case "tool_result":
			results = append(results, ev.Body)
		case "tool_progress":
			progress++
		}
	}
	if len(results) != 2 || !strings.Contains(results[0], "moved") || !strings.HasSuffix(strings.TrimSpace(results[1]), "deep/er") {
		t.Fatalf("results: %q", results)
	}
	if strings.Contains(results[1], "silo-progress") {
		t.Fatalf("marker reached the model: %q", results[1])
	}
	if progress == 0 {
		t.Fatal("no progress events")
	}
}
