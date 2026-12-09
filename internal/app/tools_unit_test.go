package app

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"silo.agent/internal/security"
)

// Every tool exposed to Python must have a silo_runtime helper that calls its
// connector.action, so adding ExposePython to a definition cannot leave Python
// without a way in.
func TestPythonToolsHaveHelpers(t *testing.T) {
	src, err := os.ReadFile("../../images/bot/silo_runtime.py")
	if err != nil {
		t.Fatal(err)
	}
	py := string(src)
	for _, d := range (&App{}).toolDefs() {
		if !d.ExposePython {
			continue
		}
		if !security.Reserved(d.Connector) {
			t.Errorf("%s: %s is not a built-in connector", d.Name, d.Connector)
		}
		if !strings.Contains(py, "\ndef "+d.PyHelper()+"(") {
			t.Errorf("silo_runtime has no %s() for the %s tool", d.PyHelper(), d.Name)
		}
		if !strings.Contains(py, `call("`+d.Connector+`", "`+d.Action+`"`) && !strings.Contains(py, "\""+d.Connector+"\",\n        \""+d.Action+"\"") {
			t.Errorf("silo_runtime.%s does not call %s.%s", d.PyHelper(), d.Connector, d.Action)
		}
	}
}

// A tool the engine gates needs a default in the rule catalog; one that gates
// itself still names the rule family it belongs to.
func TestToolRulesAreInTheCatalog(t *testing.T) {
	for _, d := range (&App{}).toolDefs() {
		if d.Connector == "" {
			if d.Name != "sleep" {
				t.Errorf("%s has no rule", d.Name)
			}
			continue
		}
		if _, ok := security.Default(d.Connector, d.Action); !ok && !d.SelfGated {
			t.Errorf("%s: %s.%s has no default in the rule catalog", d.Name, d.Connector, d.Action)
		}
	}
}

// The exposure of the built-in tools, as shipped. Changing a tool's
// ExposeCompletion / ExposePython is deliberate: update this list with it.
func TestBuiltinToolExposure(t *testing.T) {
	var chat, python, both, job []string
	for _, d := range (&App{}).toolDefs() {
		switch {
		case d.JobOnly:
			job = append(job, d.Name)
		case d.ExposeCompletion && d.ExposePython:
			both = append(both, d.Name)
		case d.ExposeCompletion:
			chat = append(chat, d.Name)
		default:
			python = append(python, d.Name)
		}
	}
	for _, l := range [][]string{chat, python, both, job} {
		sort.Strings(l)
	}
	want := map[string]string{
		"chat": "delete desktop exec_python grep patch present read skill sleep spawn_agent terminal write",
		"python": "agent_status channel chats chrome click close_tunnel create_automation decide delete_automation feed forget generate_image job_start job_stop job_watch jobs key list_automations list_bots list_dashboard list_mail list_models list_secrets list_tunnels list_voices look map_links message_agent message_bot open_tunnel put_widget read_mail remove_dashboard_card remove_widget scroll search_docs " +
			"set_proactivity set_timezone set_widget show_widget soul speak stop_agent switch_model task_add task_done task_list task_reset transcribe type update_automation upsert_dashboard_card web_read web_search",
		"both": "artifact ask_owner offer_setup recall remember",
		// Offered to no chat and no code: only a job's run that names them.
		"job": "reinforce review_memories",
	}
	for name, got := range map[string][]string{"chat": chat, "python": python, "both": both, "job": job} {
		w := strings.Fields(want[name])
		sort.Strings(w)
		if strings.Join(got, " ") != strings.Join(w, " ") {
			t.Errorf("%s-exposed tools:\n got %s\nwant %s", name, strings.Join(got, " "), strings.Join(w, " "))
		}
	}
}

// Lead-only tools are the ones a subagent's list leaves out.
func TestLeadOnlyTools(t *testing.T) {
	var got []string
	for _, d := range (&App{}).toolDefs() {
		if d.LeadOnly {
			got = append(got, d.Name)
		}
	}
	sort.Strings(got)
	want := "agent_status ask_owner channel create_automation delete_automation list_automations list_bots message_agent message_bot offer_setup set_proactivity set_timezone soul spawn_agent stop_agent switch_model task_reset update_automation"
	if strings.Join(got, " ") != want {
		t.Fatalf("lead-only tools: %s", strings.Join(got, " "))
	}
}

// Writes is what takes a change snapshot and clears the repeat guard.
func TestWritingTools(t *testing.T) {
	var got []string
	for _, d := range (&App{}).toolDefs() {
		if d.Writes {
			got = append(got, d.Name)
		}
	}
	sort.Strings(got)
	if strings.Join(got, " ") != "click delete desktop exec_python generate_image job_start key patch speak terminal type write" {
		t.Fatalf("writing tools: %s", strings.Join(got, " "))
	}
}

func TestPythonResultIsAlwaysJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1}`:    `{"a":1}`,
		`[1,2]`:      `[1,2]`,
		"remembered": `{"result":"remembered"}`,
		"":           `{"result":""}`,
	} {
		if got := pythonResult(in); got != want {
			t.Errorf("pythonResult(%q) = %s, want %s", in, got, want)
		}
	}
}

// A subagent's prompt is the core alone: nothing in it tells a subagent to
// use a tool its list leaves out, and the lead's part still follows the core
// for everyone else.
func TestSubagentPromptNamesNoLeadTool(t *testing.T) {
	sub, lead := basePrompt(true), basePrompt(false)
	if !strings.HasPrefix(lead, sub) || len(lead) == len(sub) {
		t.Fatal("the lead's base prompt is the core followed by the lead part")
	}
	for _, d := range (&App{}).toolDefs() {
		if !d.LeadOnly {
			continue
		}
		for _, name := range []string{d.Name, d.PyName} {
			// As a tool: in backticks, or called.
			if name != "" && regexp.MustCompile("`"+name+"`|\\b"+name+`\(`).MatchString(sub) {
				t.Errorf("the core prompt names %s, which a subagent does not have", name)
			}
		}
	}
	for _, h := range []string{"## Automations", "## Dashboard", "## Subagents", "<section_send />"} {
		if strings.Contains(sub, h) || !strings.Contains(lead, h) {
			t.Errorf("%q belongs to the lead part only", h)
		}
	}
}
