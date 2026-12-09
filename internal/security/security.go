package security

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

const (
	Allow = "allow"
	Ask   = "ask"
	Deny  = "deny"
	// Auto routes the action through the approval model with the Bot's
	// auto-approval policy before it runs.
	Auto = "auto"
	Star = "*"
)

const (
	Once   = "allow_once"
	Always = "always"
)

const (
	Python   = "python"
	Terminal = "terminal"
	Files    = "files"
	Desktop  = "desktop"
	Bot      = "bot"
	Secrets  = "secrets"
	Skills   = "skills"
	Web      = "web"
	Artifact = "artifact"
	Channels = "channels"
	Chats    = "chats"
	Model    = "model"
	// Automations are scheduled background prompts. Creating or changing one
	// asks by default: it keeps running unattended after the conversation ends.
	Automations = "automations"
	// Agents are a chat's subagents: parallel background loops its lead starts,
	// messages, and stops.
	Agents = "agents"
	// Tasks is the per-chat Taskboard shared by a lead and its subagents.
	Tasks = "tasks"
	// Tunnels give the owner addresses for services on the Bot's localhost.
	// Opening one is private to the owner; making one public asks.
	Tunnels = "tunnels"
	// Mailbox is the Bot's receive-only address: listing and reading the mail
	// that arrived for it. There is no send action; nothing leaves.
	Mailbox = "mailbox"
	// Bots are the other Bots of the Workspace: messaging one hands it work
	// on behalf of whoever this run is for, and its reply comes back.
	Bots = "bots"
	// Jobs are background commands on the Bot's machine: started without
	// waiting, watched, stopped; the conversation hears when one ends.
	Jobs = "jobs"
)

type Field struct {
	Label string
	Value string
}

type Prompt struct {
	Title   string
	Summary string
	Fields  []Field
}

type Row struct {
	Connector string
	Action    string
	Title     string
}

type spec struct {
	title string
	mode  string
	// manager marks an action that changes the Bot's standing setup (what
	// runs unwatched, who can reach it, who it speaks as): only its managers
	// may approve it, whoever's chat asked.
	manager bool
	// output is the action's output mode by default; empty passes.
	output  string
	hide    []string
	summary func(map[string]string) string
	fields  func(map[string]string) []Field
}

var reserved = map[string]bool{
	Python: true, Terminal: true, Files: true, Desktop: true, Bot: true, Secrets: true, Skills: true, Web: true, Artifact: true,
	Channels: true, Chats: true, Model: true, Automations: true, Agents: true, Tasks: true, Tunnels: true, Mailbox: true, Bots: true, Jobs: true,
	// Drives are mounted folders, not a connector; keep the name free of MCP slugs.
	"drives": true,
}

var catalog = map[string]spec{
	"python.run":                 {title: "Python", mode: Allow, summary: want("run Python")},
	"terminal.run":               {title: "Terminal", mode: Allow, summary: want("run a shell command")},
	"files.*":                    {title: "Files", mode: Allow, summary: want("use workspace files")},
	"desktop.*":                  {title: "Desktop", mode: Allow, summary: want("use the desktop"), hide: []string{"text"}},
	"bot.soul":                   {manager: true, title: "Soul", mode: Allow, summary: want("edit SOUL")},
	"bot.remember":               {title: "Remember", mode: Allow, summary: want("save a memory")},
	"bot.recall":                 {title: "Recall", mode: Allow, summary: want("search its memories")},
	"bot.forget":                 {title: "Forget", mode: Allow, summary: want("retire a memory")},
	"bot.set_timezone":           {manager: true, title: "Set time zone", mode: Allow, summary: want("change the time zone its schedules use")},
	"bot.search_docs":            {title: "Search documents", mode: Allow, summary: want("search the owner's indexed documents")},
	"bot.feed":                   {title: "Post to Feed", mode: Allow, summary: want("post to your Feed")},
	"bot.ask_owner":              {title: "Ask you", mode: Allow, summary: want("ask you a question, with a card to answer")},
	"bot.offer_setup":            {title: "Offer a setup", mode: Allow, summary: want("offer you a connector, channel or drive to add")},
	"bot.offer_custom_connector": {title: "Offer a connector of its own choosing", mode: Allow, summary: want("offer you a connector that is not in the library, by its address or package")},
	"bot.set_proactivity":        {manager: true, title: "Set proactivity", mode: Allow, summary: want("change how much it does unasked")},
	"bot.dashboard_list":         {title: "Read Dashboard", mode: Allow, summary: want("read your Dashboard cards")},
	"bot.dashboard_upsert":       {title: "Update Dashboard", mode: Allow, summary: want("create or update a Dashboard card")},
	"bot.dashboard_remove":       {title: "Remove Dashboard card", mode: Allow, summary: want("remove a Dashboard card")},
	"bot.widget_put":             {title: "Put a Dashboard widget", mode: Allow, summary: want("add or change a Dashboard widget")},
	"bot.widget_set":             {title: "Update a Dashboard widget", mode: Allow, summary: want("update a Dashboard widget's data")},
	"bot.widget_remove":          {title: "Remove a Dashboard widget", mode: Allow, summary: want("remove a Dashboard widget")},
	"bot.map_links":              {title: "Make map links", mode: Allow, summary: want("make links that open a place or a route in a map app")},
	"bot.widget_show":            {title: "Show a widget in the chat", mode: Allow, summary: want("draw a chart, table or other widget in the chat")},
	"bot.transcribe":             {title: "Transcribe audio", mode: Allow, output: OutCheck, summary: want("transcribe an audio file")},
	"bot.speak":                  {title: "Speak text into a file", mode: Allow, summary: want("read text aloud into an audio file")},
	"bot.list_voices":            {title: "List voices", mode: Allow, summary: want("list the voices it can speak with")},
	"bot.list_secrets":           {title: "List secret names", mode: Allow, summary: want("see the names of its secrets (never their values)")},
	"skills.load":                {title: "Load skill", mode: Allow, summary: want("load a skill")},
	"artifact.emit":              {title: "Artifact", mode: Allow, summary: want("show an artifact")},
	"artifact.app_network":       {title: "App with network", mode: Ask, summary: appNetworkSummary, fields: appFields},
	"web.search":                 {title: "Web search", mode: Allow, output: OutCheck, summary: want("search the web")},
	"web.read":                   {title: "Read a web page", mode: Allow, output: OutCheck, summary: want("read a web page")},
	"chats.read":                 {title: "Read chats", mode: Allow, output: OutCheck, summary: want("read chat messages")},
	"model.list":                 {title: "List models", mode: Allow, summary: want("list the allowed models")},
	"model.switch":               {title: "Switch model", mode: Allow, summary: switchSummary, fields: switchFields},
	"model.decide":               {title: "Ask a decision model", mode: Allow, summary: want("ask a decision model typed questions"), fields: switchFields},
	"model.image":                {title: "Generate an image", mode: Allow, summary: want("generate an image with an image model"), fields: imageFields},
	"automations.list":           {title: "List automations", mode: Allow, summary: want("list its automations")},
	"automations.create":         {manager: true, title: "Create automation", mode: Ask, summary: automationSummary("create"), fields: automationFields},
	"automations.update":         {manager: true, title: "Change automation", mode: Ask, summary: automationSummary("change"), fields: automationFields},
	"automations.delete":         {manager: true, title: "Delete automation", mode: Allow, summary: automationSummary("delete")},
	"agents.spawn":               {title: "Start subagent", mode: Allow, summary: agentSummary("start"), fields: agentFields},
	"agents.status":              {title: "Check subagents", mode: Allow, summary: want("check on its subagents")},
	"agents.message":             {title: "Message subagent", mode: Allow, summary: agentSummary("message"), fields: agentFields},
	"agents.stop":                {title: "Stop subagent", mode: Allow, summary: agentSummary("stop")},
	"bots.list":                  {title: "List Bots", mode: Allow, summary: want("see which Bots of the Workspace it can message")},
	"bots.message":               {title: "Message another Bot", mode: Auto, output: OutCheck, summary: botMessageSummary, fields: botMessageFields},
	"tasks.read":                 {title: "Read taskboard", mode: Allow, summary: want("read the taskboard")},
	"tasks.add":                  {title: "Add tasks", mode: Allow, summary: want("add tasks to the taskboard")},
	"tasks.done":                 {title: "Complete tasks", mode: Allow, summary: want("mark taskboard tasks done")},
	"tasks.reset":                {title: "Reset taskboard", mode: Allow, summary: want("clear the taskboard")},
	"jobs.start":                 {title: "Start background job", mode: Allow, summary: want("start a background job on its machine")},
	"jobs.list":                  {title: "List background jobs", mode: Allow, summary: want("list its background jobs")},
	"jobs.watch":                 {title: "Check a background job", mode: Allow, summary: want("check on a background job")},
	"jobs.stop":                  {title: "Stop background job", mode: Allow, summary: want("stop a background job")},
	"tunnels.open":               {title: "Open tunnel", mode: Allow, summary: tunnelSummary("open a tunnel to"), fields: tunnelFields},
	"tunnels.list":               {title: "List tunnels", mode: Allow, summary: want("list its tunnels")},
	"tunnels.close":              {title: "Close tunnel", mode: Allow, summary: want("close a tunnel")},
	"tunnels.public":             {manager: true, title: "Make tunnel public", mode: Ask, summary: tunnelPublicSummary, fields: tunnelFields},
	"mailbox.list":               {title: "List mail", mode: Allow, output: OutCheck, summary: want("list the mail in its mailbox")},
	"mailbox.read":               {title: "Read mail", mode: Allow, output: OutCheck, summary: want("read a message from its mailbox")},
	// One rule per channel: the action is the channel ID, so channels.* is the
	// mode for every channel until an individual rule overrides it.
	"channels.*": {manager: true, title: "Channel", mode: Allow, summary: channelSummary, fields: channelFields},
}

func switchSummary(args map[string]string) string {
	if m := strings.TrimSpace(args["model"]); m != "" {
		return "This Bot wants to switch this conversation to the “" + m + "” model."
	}
	return "This Bot wants to switch to another model."
}

func switchFields(args map[string]string) []Field {
	if m := strings.TrimSpace(args["model"]); m != "" {
		return []Field{{Label: "Model", Value: m}}
	}
	return nil
}

// imageFields show what is asked for and of which model: an image costs
// money, so an owner who set the rule to Ask sees what they pay for.
func imageFields(args map[string]string) []Field {
	var out []Field
	if p := strings.TrimSpace(args["prompt"]); p != "" {
		out = append(out, Field{Label: "Prompt", Value: p})
	}
	if m := strings.TrimSpace(args["model"]); m != "" {
		out = append(out, Field{Label: "Model", Value: m})
	}
	if n := strings.TrimSpace(args["count"]); n != "" && n != "1" {
		out = append(out, Field{Label: "Images", Value: n})
	}
	return out
}

func tunnelSummary(verb string) func(map[string]string) string {
	return func(args map[string]string) string {
		if p := strings.TrimSpace(args["port"]); p != "" {
			return "This Bot wants to " + verb + " port " + p + " on its machine."
		}
		return "This Bot wants to " + verb + " a service on its machine."
	}
}

// tunnelPublicSummary says plainly what a public tunnel is: it is the one
// tunnel action that reaches people other than the owner.
func appNetworkSummary(args map[string]string) string {
	what := "an app"
	if p := strings.TrimSpace(args["path"]); p != "" {
		what = "the app " + p
	}
	return "This Bot wants to show " + what + " that can reach the internet: it could load code from other sites and send what you type into it elsewhere."
}

func appFields(args map[string]string) []Field {
	var out []Field
	if v := strings.TrimSpace(args["path"]); v != "" {
		out = append(out, Field{Label: "App", Value: v})
	}
	if v := strings.TrimSpace(args["title"]); v != "" {
		out = append(out, Field{Label: "Title", Value: v})
	}
	return out
}

func tunnelPublicSummary(args map[string]string) string {
	port := "a service"
	if p := strings.TrimSpace(args["port"]); p != "" {
		port = "port " + p
	}
	return "This Bot wants to make " + port + " on its machine public: anyone with the link can open it, without signing in."
}

func tunnelFields(args map[string]string) []Field {
	var out []Field
	if v := strings.TrimSpace(args["port"]); v != "" {
		out = append(out, Field{Label: "Port", Value: v})
	}
	return out
}

func automationSummary(verb string) func(map[string]string) string {
	return func(args map[string]string) string {
		name := strings.TrimSpace(args["name"])
		if name == "" {
			name = strings.TrimSpace(args["automation"])
		}
		if name != "" {
			return "This Bot wants to " + verb + " the automation “" + name + "”."
		}
		return "This Bot wants to " + verb + " an automation."
	}
}

func automationFields(args map[string]string) []Field {
	var out []Field
	if v := strings.TrimSpace(args["schedule"]); v != "" {
		out = append(out, Field{Label: "Schedule", Value: v})
	}
	if v := strings.TrimSpace(args["prompt"]); v != "" {
		out = append(out, Field{Label: "Prompt", Value: v})
	}
	return out
}

func agentSummary(verb string) func(map[string]string) string {
	return func(args map[string]string) string {
		if name := strings.TrimSpace(args["name"]); name != "" {
			return "This Bot wants to " + verb + " the subagent “" + name + "”."
		}
		return "This Bot wants to " + verb + " a subagent."
	}
}

func agentFields(args map[string]string) []Field {
	var out []Field
	if v := strings.TrimSpace(args["model"]); v != "" {
		out = append(out, Field{Label: "Model", Value: v})
	}
	if v := strings.TrimSpace(args["goal"]); v != "" {
		out = append(out, Field{Label: "Goal", Value: v})
	}
	if v := strings.TrimSpace(args["text"]); v != "" {
		out = append(out, Field{Label: "Message", Value: v})
	}
	return out
}

func botMessageSummary(args map[string]string) string {
	if name := strings.TrimSpace(args["bot"]); name != "" {
		return "This Bot wants to hand work to the Bot “" + name + "”, which answers with its own connections and files."
	}
	return "This Bot wants to hand work to another Bot."
}

func botMessageFields(args map[string]string) []Field {
	var out []Field
	if v := strings.TrimSpace(args["text"]); v != "" {
		out = append(out, Field{Label: "Message", Value: v})
	}
	if v := strings.TrimSpace(args["files"]); v != "" {
		out = append(out, Field{Label: "Files", Value: v})
	}
	return out
}

func channelSummary(args map[string]string) string {
	if name := strings.TrimSpace(args["channel"]); name != "" {
		return "This Bot wants to send a message to the “" + name + "” channel."
	}
	return "This Bot wants to send a message to a channel."
}

func channelFields(args map[string]string) []Field {
	var out []Field
	if name := strings.TrimSpace(args["channel"]); name != "" {
		out = append(out, Field{Label: "Channel", Value: name})
	}
	if to := strings.TrimSpace(args["to"]); to != "" {
		out = append(out, Field{Label: "To", Value: to})
	}
	if text := args["text"]; text != "" {
		out = append(out, Field{Label: "Message", Value: text})
	}
	return out
}

func want(s string) func(map[string]string) string {
	return func(map[string]string) string { return "This Bot wants to " + s + "." }
}

func Reserved(slug string) bool {
	return reserved[slug]
}

func BuiltinRows() []Row {
	return []Row{
		{Python, "run", "Python"},
		{Terminal, "run", "Terminal"},
		{Files, Star, "Files"},
		{Desktop, Star, "Desktop"},
		{Bot, "soul", "Soul"},
		{Bot, "remember", "Remember"},
		{Bot, "recall", "Recall"},
		{Bot, "forget", "Forget"},
		{Bot, "set_timezone", "Set time zone"},
		{Bot, "search_docs", "Search documents"},
		{Bot, "feed", "Post to Feed"},
		{Bot, "ask_owner", "Ask you"},
		{Bot, "set_proactivity", "Set proactivity"},
		{Bot, "offer_setup", "Offer a setup"},
		{Bot, "offer_custom_connector", "Offer a connector of its own choosing"},
		{Bot, "dashboard_list", "Read Dashboard"},
		{Bot, "dashboard_upsert", "Update Dashboard"},
		{Bot, "dashboard_remove", "Remove Dashboard card"},
		{Bot, "widget_put", "Put a Dashboard widget"},
		{Bot, "widget_set", "Update a Dashboard widget"},
		{Bot, "widget_remove", "Remove a Dashboard widget"},
		{Bot, "map_links", "Make map links"},
		{Bot, "widget_show", "Show a widget in the chat"},
		{Bot, "transcribe", "Transcribe audio"},
		{Bot, "speak", "Speak text into a file"},
		{Bot, "list_voices", "List voices"},
		{Skills, "load", "Load skill"},
		{Artifact, "emit", "Artifact"},
		{Artifact, "app_network", "App with network"},
		{Web, "search", "Web search"},
		{Web, "read", "Read a web page"},
		{Chats, "read", "Read chats"},
		{Model, "list", "List models"},
		{Model, "switch", "Switch model"},
		{Model, "decide", "Ask a decision model"},
		{Model, "image", "Generate an image"},
		{Automations, "list", "List automations"},
		{Automations, "create", "Create automation"},
		{Automations, "update", "Change automation"},
		{Automations, "delete", "Delete automation"},
		{Agents, "spawn", "Start subagent"},
		{Agents, "status", "Check subagents"},
		{Agents, "message", "Message subagent"},
		{Agents, "stop", "Stop subagent"},
		{Bots, "list", "List Bots"},
		{Bots, "message", "Message another Bot"},
		{Tasks, "read", "Read taskboard"},
		{Tasks, "add", "Add tasks"},
		{Tasks, "done", "Complete tasks"},
		{Tasks, "reset", "Reset taskboard"},
		{Jobs, "start", "Start background job"},
		{Jobs, "list", "List background jobs"},
		{Jobs, "watch", "Check a background job"},
		{Jobs, "stop", "Stop background job"},
		{Tunnels, "open", "Open tunnel"},
		{Tunnels, "list", "List tunnels"},
		{Tunnels, "close", "Close tunnel"},
		{Tunnels, "public", "Make tunnel public"},
		{Mailbox, "list", "List mail"},
		{Mailbox, "read", "Read mail"},
	}
}

func Key(connector, action string) string {
	return connector + "." + action
}

func Rule(s string) string {
	switch s {
	case Allow, Deny, Auto:
		return s
	default:
		return Ask
	}
}

func Vote(s string) string {
	switch s {
	case "allow", Once:
		return Once
	case Always:
		return Always
	case Deny:
		return Deny
	default:
		return ""
	}
}

func Granted(vote string) bool {
	return vote != Deny && vote != "canceled" && vote != ""
}

func Default(connector, action string) (string, bool) {
	if s, ok := lookup(connector, action); ok && s.mode != "" {
		return s.mode, true
	}
	if connector == Secrets {
		return Ask, true
	}
	return "", false
}

func Redact(connector, action, argsJSON string) string {
	s, ok := lookup(connector, action)
	if !ok || len(s.hide) == 0 {
		return argsJSON
	}
	args := parseArgs(argsJSON)
	for _, k := range s.hide {
		delete(args, k)
	}
	if len(args) == 0 {
		return "{}"
	}
	b, err := json.Marshal(args)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func Describe(connector, action, argsJSON string) Prompt {
	args := parseArgs(argsJSON)
	if connector == Secrets {
		name := action
		if name == "" || name == "get" {
			name = args["name"]
		} else if args["name"] == "" {
			args["name"] = name
		}
		return secretPrompt(name)
	}
	if k, ok := lookup(connector, action); ok {
		p := Prompt{Title: k.title, Summary: k.summary(args)}
		if k.fields != nil {
			p.Fields = k.fields(args)
		} else {
			p.Fields = visibleFields(args, k.hide)
		}
		return p
	}
	return generic(connector, action, args)
}

// ManagerOnly reports whether only the Bot's managers may approve the action:
// one that changes its standing setup, or a channel send (a channel speaks as
// whoever linked it).
func ManagerOnly(connector, action string) bool {
	k, ok := lookup(connector, action)
	return ok && k.manager
}

func lookup(connector, action string) (spec, bool) {
	if k, ok := catalog[Key(connector, action)]; ok {
		return k, true
	}
	if action != Star {
		if k, ok := catalog[Key(connector, Star)]; ok {
			return k, true
		}
	}
	return spec{}, false
}

func secretPrompt(name string) Prompt {
	p := Prompt{
		Title:   "Read a secret",
		Summary: "This Bot wants a stored secret. The value is not shown here.",
	}
	if name != "" {
		p.Summary = "This Bot wants the stored secret “" + name + "”. The value is not shown here."
		p.Fields = []Field{{Label: "Secret", Value: name}}
	}
	return p
}

func generic(connector, action string, args map[string]string) Prompt {
	p := Prompt{
		Title:   phrase(action) + " · " + phrase(connector),
		Summary: "This Bot wants to " + strings.ToLower(phrase(action)) + " (" + phrase(connector) + ").",
		Fields:  visibleFields(args, nil),
	}
	return p
}

func visibleFields(args map[string]string, hide []string) []Field {
	skip := map[string]bool{}
	for _, k := range hide {
		skip[k] = true
	}
	var out []Field
	for _, key := range sortedKeys(args) {
		if skip[key] {
			continue
		}
		v := args[key]
		if v == "" {
			continue
		}
		out = append(out, Field{Label: phrase(key), Value: v})
	}
	return out
}

func parseArgs(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return out
	}
	for k, v := range obj {
		if v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			out[k] = t
		case float64, bool:
			b, _ := json.Marshal(t)
			out[k] = string(b)
		}
	}
	return out
}

func phrase(s string) string {
	s = strings.ReplaceAll(s, ".", " ")
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	parts := strings.Fields(s)
	for i, p := range parts {
		r := []rune(strings.ToLower(p))
		if len(r) == 0 {
			continue
		}
		r[0] = unicode.ToUpper(r[0])
		parts[i] = string(r)
	}
	return strings.Join(parts, " ")
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
