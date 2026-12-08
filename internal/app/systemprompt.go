package app

import (
	"fmt"
	"strings"

	"silo.agent/internal/app/access"
	"silo.agent/internal/app/automation"
	"silo.agent/internal/app/channel"
	"silo.agent/internal/app/connector"
	"silo.agent/internal/app/knowledge"
	"silo.agent/internal/app/run"
	"silo.agent/internal/app/skill"
	"silo.agent/internal/config"
	"silo.agent/internal/db"
	"silo.agent/internal/lang"
	"silo.agent/internal/llm"
	"silo.agent/internal/prompts"
	"silo.agent/internal/skills"
)

// promptSection is one ordered block of the system prompt. An empty body is
// dropped when the builder renders it. A trailing section is placed after the
// last cache breakpoint: it belongs to one conversation, or changes on its own.
type promptSection struct {
	title    string
	body     string
	trailing bool
}

func (s promptSection) render() string {
	body := strings.TrimSpace(s.body)
	if body == "" {
		return ""
	}
	if s.title == "" {
		return "\n\n" + body
	}
	return "\n\n## " + s.title + "\n" + body
}

// promptContext is the per-run snapshot providers read from. It is built from
// the DB and never carries worker state.
type promptContext struct {
	bot        *db.Bot
	connectors []connector.View
	skills     []skills.Info
	// channel is the origin channel when this run came from one; channels is
	// every enabled channel the Bot can send to.
	channel  *db.Channel
	channels []db.Channel
	// automation is set when a scheduled automation started this run.
	automation *db.Automation
	// memories is the Bot's memory section (all of them, or their
	// digest); it changes whenever one is saved, so it trails the cached tiers.
	memories string
	// subagent is set when this run is a subagent's.
	subagent *db.Subagent
	// peer is set when this run answers another Bot's message.
	peer *db.BotMessage
	// room is set when this run is a Bot's in its seat in a room.
	room *db.RoomBot
	// drives are the Bot's saved drives (mounted under /workspace/drives).
	drives []db.Drive
	// knowledge are the Bot's indexed folders (search_docs).
	knowledge []db.KnowledgeFolder
}

// promptProvider contributes ordered sections for the current session.
type promptProvider func(promptContext) []promptSection

// promptProviders is the ordered list of session-dependent prompt sources. The
// main SYSTEM.md always leads; append a provider here to extend the engine.
func (a *App) promptProviders() []promptProvider {
	return []promptProvider{
		a.peopleSections,
		a.memorySections,
		a.connectorSections,
		a.skillSections,
		a.channelSections,
		a.driveSections,
		a.knowledgeSections,
		a.networkSections,
		a.decideSections,
		a.imageSections,
		a.voiceSections,
		a.tunnelSections,
		a.mailSections,
		a.automationSections,
		a.subagentSections,
		a.botMessageSections,
		a.roomSections,
	}
}

// peopleSections tells a Bot several people use who they are, so it can
// tell their messages apart (each carries its writer on its stamp). A Bot
// with one person gets nothing: its prompt is as it always was. A change of
// people rewrites the session tier, one cache miss, as a new connector does.
func (a *App) peopleSections(pc promptContext) []promptSection {
	people := access.People(a.DB, pc.bot.ID)
	if len(people) < 2 {
		return nil
	}
	var names []string
	for _, id := range people {
		n := access.Email(a.DB, id)
		if access.BotRole(a.DB, pc.bot.ID, id) == access.RoleManage {
			n += " (manages you)"
		}
		names = append(names, n)
	}
	return []promptSection{{title: "People", body: "People who use you: " + strings.Join(names, ", ") + ". Each message says who wrote it."}}
}

// SystemPromptText is the Bot's system prompt as one text, for tests.
func (a *App) SystemPromptText(botID string) string {
	var b strings.Builder
	for _, blk := range a.buildSystemBlocks(botID) {
		b.WriteString(blk.Text)
	}
	return b.String()
}

// memorySections is the Bot's memories, first among the trailing
// sections: the ones after it belong to a single conversation.
func (a *App) memorySections(pc promptContext) []promptSection {
	return []promptSection{{title: "Memories", body: pc.memories, trailing: true}}
}

// channelSections tells the model what channels exist and, when the run came
// from one, embeds that channel's user-configured prompt plus the section
// delivery contract.
func (a *App) channelSections(pc promptContext) []promptSection {
	return []promptSection{
		{title: "Channels", body: channel.ListPrompt(pc.channels, pc.channel)},
		{title: "This conversation", body: channel.ConversationPrompt(pc.channel), trailing: true},
	}
}

// decideSections explains the decide tool, only while the operator has allowed
// a decision model. It names the operator's models and nothing of the Bot's,
// so it is the same text for every Bot.
func (a *App) decideSections(promptContext) []promptSection {
	return []promptSection{{title: "Decisions", body: a.Models.DecidePrompt(prompts.Decide)}}
}

// imageSections explains generate_image, only while the operator has picked an
// image model. It names the operator's models and nothing of the Bot's, so it
// is the same text for every Bot.
func (a *App) imageSections(promptContext) []promptSection {
	return []promptSection{{title: "Images", body: a.ImageGen.Prompt(prompts.Images)}}
}

// voiceSections says what a spoken turn is, only while calls are on. The same
// text for every Bot.
func (a *App) voiceSections(promptContext) []promptSection {
	if !a.Voice.CallEnabled() {
		return nil
	}
	return []promptSection{{title: "Voice calls", body: prompts.Voice}}
}

// tunnelSections explains the tunnel tools, only while the operator has tunnels
// on and a domain for them. The text is the same for every Bot, so it stays in
// the cached prefix.
func (a *App) tunnelSections(promptContext) []promptSection {
	return []promptSection{{title: "Tunnels", body: a.Tunnels.Prompt(prompts.Tunnels)}}
}

// mailSections gives the Bot its own address and the mail tools, only while
// the operator has mail on and a domain for it. The address changes only when
// the owner rotates it, so the section sits in the session tier.
func (a *App) mailSections(pc promptContext) []promptSection {
	return []promptSection{{title: "Mailbox", body: a.Mail.Prompt(prompts.Mail, pc.bot.ID)}}
}

// driveSections lists the Bot's drives for the session tier.
func (a *App) driveSections(pc promptContext) []promptSection {
	return []promptSection{{title: "Drives", body: a.Drives.Prompt(pc.drives)}}
}

// systemPromptBuilder assembles the system prompt as ordered cache tiers, the
// longest-lived first, each ending in a cache breakpoint:
//
//  1. the base prompt — the same bytes for every Bot, so with the tool list
//     it is one cache entry shared by all of them;
//  2. this Bot's session: its name, connectors, skills, channels, drives;
//  3. SOUL, which the Bot edits now and then.
//
// What follows has no breakpoint of its own (a provider allows four, and the
// last belongs to the conversation): memories, then the notes of
// this one conversation. A run builds the prompt once and never rebuilds it.
type systemPromptBuilder struct {
	base string
	bot  *db.Bot
	// bare leaves SOUL out: a job's run is not the Bot speaking.
	bare     bool
	sections []promptSection
	trailing []promptSection
}

func (b *systemPromptBuilder) add(s promptSection) {
	if strings.TrimSpace(s.body) == "" {
		return
	}
	b.sections = append(b.sections, s)
}

// Blocks renders the prompt as cache-aware blocks. A block with CacheAfter ends
// a provider cache breakpoint. Empty blocks are dropped and their breakpoint
// carries back to the previous block.
func (b *systemPromptBuilder) Blocks() []llm.SystemBlock {
	var session strings.Builder
	session.WriteString("\n\n## This Bot\n")
	if b.bot.Name != "" {
		fmt.Fprintf(&session, "This Bot's name is %s.", b.bot.Name)
		if d := strings.TrimRight(strings.TrimSpace(b.bot.Description), "."); d != "" {
			fmt.Fprintf(&session, " Description: %s.", d)
		}
		session.WriteString("\n\n")
	}
	session.WriteString(lang.Prompt(b.bot.Language))
	for _, sec := range b.sections {
		session.WriteString(sec.render())
	}
	var trailing strings.Builder
	for _, sec := range b.trailing {
		trailing.WriteString(sec.render())
	}

	var soul strings.Builder
	if !b.bare {
		soul.WriteString("\n\n## SOUL\n")
		if t := strings.TrimSpace(b.bot.Soul); t != "" {
			soul.WriteString(t)
		} else {
			soul.WriteString("(empty — write it with silo_runtime.soul.)")
		}
	}

	raw := []llm.SystemBlock{
		{Text: b.base, CacheAfter: true},
		{Text: session.String(), CacheAfter: true},
		{Text: soul.String(), CacheAfter: true},
		{Text: trailing.String()},
	}
	out := make([]llm.SystemBlock, 0, len(raw))
	for _, blk := range raw {
		if strings.TrimSpace(blk.Text) == "" {
			if blk.CacheAfter && len(out) > 0 {
				out[len(out)-1].CacheAfter = true
			}
			continue
		}
		out = append(out, blk)
	}
	return out
}

// basePrompt is the first tier: the same bytes for every Bot. A subagent gets
// the core alone; its tool list has none of what the lead part describes, and
// that list already gives it a cache entry of its own.
func basePrompt(subagent bool) string {
	if subagent {
		return strings.TrimSpace(prompts.System)
	}
	return strings.TrimSpace(prompts.System) + "\n\n" + strings.TrimSpace(prompts.Lead)
}

// networkSections explains the egress filter, only while the operator has it
// on and the engine can run it. The same text for every Bot: what of the
// operator's own network is open comes from operator config alone.
func (a *App) networkSections(promptContext) []promptSection {
	if a.Egress == nil || !a.Egress.Enabled() {
		return nil
	}
	body := prompts.Network
	if what := insideWords(a.cfg()); what != "" {
		body = strings.TrimRight(body, "\n") + "\n\n" + strings.ReplaceAll(prompts.NetworkInside, "{what}", what)
	}
	return []promptSection{{title: "Network", body: body}}
}

// insideWords names what of the operator's own network the boxes reach, or
// "" for nothing.
func insideWords(cfg config.Config) string {
	open, allow := cfg.EgressInternal()
	switch {
	case open && len(allow) > 0:
		return "its private addresses, except link-local and cloud metadata ones, and also " + strings.Join(allow, ", ") + ","
	case open:
		return "its private addresses, except link-local and cloud metadata ones,"
	case len(allow) > 0:
		return "these addresses (an address with a port only on that port): " + strings.Join(allow, ", ") + ","
	}
	return ""
}

// buildSystemBlocks loads the session and returns the ordered, cache-aware
// system prompt. An optional origin makes the prompt aware of the channel a run
// came from; that per-run note is placed last.
func (a *App) buildSystemBlocks(botID string, origin ...*run.Origin) []llm.SystemBlock {
	if a.DB == nil {
		return []llm.SystemBlock{{Text: basePrompt(false)}}
	}
	var bot db.Bot
	if err := a.DB.First(&bot, "id = ?", botID).Error; err != nil {
		return []llm.SystemBlock{{Text: basePrompt(false)}}
	}
	var o *run.Origin
	if len(origin) > 0 {
		o = origin[0]
	}
	if p := profileOf(o); p != nil {
		// A job's run has its own prompt and is told only whose Bot this is.
		b := &systemPromptBuilder{base: strings.TrimSpace(p.Prompt()), bot: &bot, bare: true}
		for _, sec := range a.peopleSections(promptContext{bot: &bot}) {
			b.add(sec)
		}
		return b.Blocks()
	}
	pc := a.promptContext(botID, &bot, o)
	b := &systemPromptBuilder{base: basePrompt(isSubagent(o)), bot: &bot}
	for _, p := range a.promptProviders() {
		for _, sec := range p(pc) {
			if sec.trailing {
				if strings.TrimSpace(sec.body) != "" {
					b.trailing = append(b.trailing, sec)
				}
				continue
			}
			b.add(sec)
		}
	}
	return b.Blocks()
}

// promptContext snapshots the session state providers may depend on.
func (a *App) promptContext(botID string, bot *db.Bot, origin *run.Origin) promptContext {
	pc := promptContext{bot: bot, skills: a.Skills.Enabled(botID)}
	pc.connectors = a.Connectors.Views(botID)
	pc.channels = a.Channels.Enabled(botID)
	pc.drives = a.Drives.BotDrives(botID)
	pc.knowledge = a.Knowledge.Folders(botID)
	pc.memories = a.Memory.Prompt(botID)
	if origin != nil {
		pc.channel = origin.Channel
		pc.automation = origin.Automation
		pc.subagent = origin.Subagent
		pc.peer = origin.Peer
		pc.room = origin.Room
	}
	return pc
}

// roomSections is the note of a run in a room seat: who is there and when to
// answer. It is the conversation's, after the last cache breakpoint.
func (a *App) roomSections(pc promptContext) []promptSection {
	if pc.room == nil {
		return nil
	}
	return []promptSection{{title: "This conversation", body: a.Rooms.Prompt(pc.room, prompts.Room), trailing: true}}
}

// knowledgeSections lists the indexed folders for the session tier.
func (a *App) knowledgeSections(pc promptContext) []promptSection {
	return []promptSection{{title: "Searchable documents", body: knowledge.Prompt(pc.knowledge)}}
}

// automationSections adds the per-run note when an automation started the run.
func (a *App) automationSections(pc promptContext) []promptSection {
	if pc.automation == nil {
		return nil
	}
	return []promptSection{{title: "This run", body: automation.Prompt(pc.automation), trailing: true}}
}

// skillSections lists the enabled skills for the session tier.
func (a *App) skillSections(pc promptContext) []promptSection {
	return []promptSection{{title: "Skills", body: skill.Prompt(pc.skills)}}
}

// connectorSections lists the attached connectors for the session tier.
func (a *App) connectorSections(pc promptContext) []promptSection {
	return []promptSection{{title: "Connectors", body: a.Connectors.Prompt(pc.connectors)}}
}
